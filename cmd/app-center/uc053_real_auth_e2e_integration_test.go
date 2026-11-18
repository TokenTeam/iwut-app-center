package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	appver "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_version"
	author "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_authoring"
	dist "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_distribution"
	pub "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_publication"
	query "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_query"
	resource "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_resource"
	review "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_review"
	ver "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_version"
	id "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/identity"
	delegation "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/oauth_delegation"
	rp "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/reviewer_permission"
	catalog "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/scope_catalog"
	manage "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/scope_management"
	sp "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_permission"
	scope "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_scope"
	source "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_scope_source"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	m "go.mongodb.org/mongo-driver/v2/mongo"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"iwut-app-center/internal/adapter/transport"
	"iwut-app-center/internal/config"
)

func TestE2E_UCAPP053_RealAuthScriptExecution(t *testing.T) {
	if os.Getenv("UC053_AUTH_CONTAINER") == "" {
		t.Skip("run scripts/test-uc053-auth-app-integration.sh with both local images")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	dbClient, _ := e2eIsolatedDatabase(t, ctx, false)
	db := dbClient.Database(os.Getenv("UC053_APP_DATABASE"))
	authDB := dbClient.Database(os.Getenv(authCenterIntegrationDatabaseEnv))
	ownerID, ownerSession := uc033RegisterOAuthOwner(t, ctx, authDB, "uc053-owner")
	reviewer := registerAuthFixture(t, ctx)
	administrator := registerAuthFixture(t, ctx)
	reader := registerAuthFixture(t, ctx)

	authTarget := os.Getenv(authCenterIntegrationTargetEnv)
	appTarget := os.Getenv(uc033AppGRPCEnv)
	dial := func(target string) *grpc.ClientConn {
		conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	authDirect, app := dial(authTarget), dial(appTarget)
	issuerKey, err := os.ReadFile(os.Getenv("UC053_IDENTITY_CALLER_KEY_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	issuer := uc002AuthConnection(t, issuerKey, "gateway", os.Getenv(config.ServiceIdentityKIDEnv), authTarget)
	appPEM, err := base64.StdEncoding.DecodeString(os.Getenv(config.ServiceIdentityPrivateKeyEnv))
	if err != nil {
		t.Fatal(err)
	}
	appCaller := uc002AuthConnection(t, appPEM, os.Getenv(config.ServiceIdentityIDEnv), os.Getenv(config.ServiceIdentityKIDEnv), authTarget)
	identity := func(session, audience string) string {
		t.Helper()
		request := &id.IssueUserIdentityFromSessionRequest{Audience: audience}
		result, err := id.NewUserIdentityServiceClient(issuer).IssueUserIdentityFromSession(metadata.AppendToOutgoingContext(ctx, "x-iwut-session", session), request)
		if err != nil || result.GetIdentityJws() == "" {
			t.Fatalf("Auth USER issue for %s: %v", audience, err)
		}
		return result.GetIdentityJws()
	}
	withUser := func(token string) context.Context {
		return metadata.AppendToOutgoingContext(ctx, transport.IdentityHeader, token)
	}
	bootstrap := exec.CommandContext(ctx, "docker", "exec", os.Getenv("UC053_AUTH_CONTAINER"), "/app/auth-center",
		"bootstrap-platform-admin", "--auth-id", administrator.authID)
	if out, err := bootstrap.CombinedOutput(); err != nil || !bytes.Contains(out, []byte(`"applied":true`)) {
		t.Fatalf("bootstrap isolated administrator: %v %s", err, out)
	}
	adminCtx := withUser(identity(administrator.session, "iwut-auth-center"))
	reviewerAPI := rp.NewReviewerPermissionServiceClient(authDirect)
	scriptPermission := sp.NewScriptPermissionServiceClient(authDirect)
	for _, permission := range []sp.ScriptPermission{
		sp.ScriptPermission_SCRIPT_PERMISSION_REVIEW,
		sp.ScriptPermission_SCRIPT_PERMISSION_PUBLISH,
		sp.ScriptPermission_SCRIPT_PERMISSION_SUSPEND,
		sp.ScriptPermission_SCRIPT_PERMISSION_RESTORE,
	} {
		current, err := scriptPermission.GetScriptPermissions(adminCtx, &sp.GetScriptPermissionsRequest{SubjectAuthId: reviewer.authID})
		if err != nil {
			t.Fatal("read current script permissions", err)
		}
		if _, err := scriptPermission.ManageScriptPermission(adminCtx, &sp.ManageScriptPermissionRequest{
			SubjectAuthId: reviewer.authID, Permission: permission, Action: sp.ScriptPermissionAction_SCRIPT_PERMISSION_ACTION_GRANT,
			ExpectedPermissionRevision: proto.Int64(current.GetPermissionRevision()), Reason: "isolated UC053 acceptance",
		}); err != nil {
			t.Fatal("grant script permission", err)
		}
	}
	for _, permission := range []string{"app.version.review", "app.profile.review"} {
		current, err := reviewerAPI.GetApplicationReviewPermissions(adminCtx, &rp.GetApplicationReviewPermissionsRequest{SubjectAuthId: reviewer.authID})
		if err != nil {
			t.Fatal("read current App review permissions", err)
		}
		if _, err := reviewerAPI.ManageApplicationReviewPermission(adminCtx, &rp.ManageApplicationReviewPermissionRequest{
			SubjectAuthId: reviewer.authID, Permission: permission, Action: rp.ReviewerPermissionAction_REVIEWER_PERMISSION_ACTION_GRANT,
			ExpectedRevision: proto.Int64(current.GetPermissionRevision()), Reason: "isolated UC053 acceptance",
		}); err != nil {
			t.Fatal("grant App review permission", err)
		}
	}
	ownerToken, reviewerToken := identity(ownerSession, "iwut-app-center"), identity(reviewer.session, "iwut-app-center")
	ownerCtx, reviewerCtx := withUser(ownerToken), withUser(reviewerToken)
	readerCtx := withUser(identity(reader.session, "iwut-app-center"))
	verifyProjection := os.Getenv("UC053_TEST_SYNC_PROJECTION") == "1"
	appAPI := &uc033AppAPI{t: t, ctx: ctx, baseURL: "http://" + os.Getenv(uc033AppHTTPEnv)}

	authors := author.NewScriptAuthoringServiceClient(app)
	script, err := authors.CreateOwnScriptResource(ownerCtx, &resource.CreateScriptResourceRequest{Name: "UC053 test script", Purpose: "Scoped exact content"})
	if err != nil {
		t.Fatal("create script resource", err)
	}
	resourceID := script.GetResourceId()
	name := "script." + resourceID
	resourceRef := &scope.ResourceRef{Resource: &scope.ResourceRef_ScriptResource{ScriptResource: &scope.ScriptResourceRef{ResourceId: resourceID}}}

	readDefinition := func(expectedAvailable bool) *scope.ScopeItemDefinition {
		t.Helper()
		names := []string{"openid", name, "missing.scope"}
		sort.Strings(names)
		c := catalog.NewScopeCatalogClient(appCaller)
		out, err := c.BatchGetScopeDefinitions(ctx, &catalog.BatchGetScopeDefinitionsRequest{Names: names})
		if err != nil || len(out.GetResults()) != len(names) || out.GetObservedAt() == nil ||
			out.GetResults()[0].GetNotFound() == nil || out.GetResults()[1].GetFound().GetRevision() < 1 ||
			out.GetResults()[2].GetFound().GetResourceRef().GetScriptResource().GetResourceId() != resourceID ||
			out.GetResults()[2].GetFound().GetAvailable() != expectedAvailable {
			t.Fatalf("real batch read (available=%v): %v", expectedAvailable, err)
		}
		return out.GetResults()[2].GetFound()
	}
	readReceipt := func(aggregate string) {
		t.Helper()
		e2eWaitForScriptScopeConfirmation(t, ctx, db, aggregate)
		var local struct {
			Operation         string `bson:"operationId"`
			ConfirmedDigest   string `bson:"confirmedTargetDigest"`
			ConfirmedRevision int64  `bson:"confirmedSourceRevision"`
		}
		if err := db.Collection("script_scope_sources").FindOne(ctx, bson.M{"_id": aggregate}).Decode(&local); err != nil {
			t.Fatal("read App source evidence", err)
		}
		if err := db.Collection("script_scope_operations").FindOne(ctx, bson.M{"_id": local.Operation}).Err(); err != nil {
			t.Fatal("missing App transaction operation", err)
		}
		out, err := source.NewScriptScopeSourceServiceClient(appCaller).GetScopeSourceOperation(ctx, &source.GetScopeSourceOperationRequest{OperationId: local.Operation})
		if err != nil || out.GetAggregateKey() != aggregate || out.GetTargetDigest() != local.ConfirmedDigest || out.GetSourceRevision() != local.ConfirmedRevision {
			t.Fatalf("Auth persisted receipt does not match App confirmation: %v", err)
		}
	}

	makeScript := func(label, text string, revision int64, probeRollback bool) *ver.ScriptVersion {
		t.Helper()
		draft, err := authors.CreateOwnScriptVersionDraft(ownerCtx, &ver.CreateScriptVersionDraftRequest{ResourceId: resourceID, Draft: &ver.CreateScriptVersionDraftInput{
			VersionLabel: label, ContentFormat: "json", ContentText: text,
		}})
		if err != nil {
			t.Fatal("create exact script version", err)
		}
		submit := &ver.SubmitScriptVersionReviewRequest{ResourceId: resourceID, VersionId: draft.GetVersionId(), Command: &ver.SubmitScriptVersionReviewInput{ExpectedRevision: 1}}
		if probeRollback {
			uc053AssertSourceRollback(t, ctx, db, resourceID, func() error {
				_, err := authors.SubmitOwnScriptVersionReview(ownerCtx, submit)
				return err
			})
		}
		submitted, err := authors.SubmitOwnScriptVersionReview(ownerCtx, submit)
		if err != nil {
			t.Fatal("submit after rollback probe", err)
		}
		if probeRollback {
			readReceipt("RESOURCE_STATE:" + resourceID)
			readDefinition(false)
		}
		detail, err := query.NewScriptQueryServiceClient(app).GetScriptReview(reviewerCtx, &query.GetScriptReviewRequest{
			ResourceId: resourceID, VersionId: draft.GetVersionId(), ReviewId: submitted.GetReviewId(),
		})
		if err != nil {
			t.Fatal("read script review checks", err)
		}
		checks := make([]string, 0, len(detail.GetChecks()))
		for _, check := range detail.GetChecks() {
			checks = append(checks, check.GetId())
		}
		_, err = review.NewScriptReviewServiceClient(app).DecideScriptVersionReview(reviewerCtx, &review.DecideScriptVersionReviewRequest{
			ResourceId: resourceID, VersionId: draft.GetVersionId(), ReviewId: submitted.GetReviewId(),
			Command: &review.DecideScriptVersionReviewInput{ExpectedVersionRevision: detail.GetVersion().GetRevision(), PolicyVersion: detail.GetPolicyVersion(),
				Decision: review.ScriptReviewAction_SCRIPT_REVIEW_ACTION_APPROVE, ConfirmedCheckIds: checks},
		})
		if err != nil {
			t.Fatal("approve exact script", err)
		}
		readReceipt("CONTENT_REGISTRATION:" + resourceID + ":json:" + draft.GetDigest())
		commandResult, err := pub.NewScriptPublicationServiceClient(app).PublishScriptVersion(reviewerCtx, &pub.PublishScriptVersionRequest{
			ResourceId: resourceID, VersionId: draft.GetVersionId(), Command: &pub.ScriptPublicationRevisionInput{ExpectedPublicationRevision: revision},
		})
		if err != nil {
			t.Fatal("publish exact script", err)
		}
		if verifyProjection && probeRollback {
			state := commandResult.GetState()
			if state.GetScopeSync().GetSyncStatus() != resource.ScriptScopeSyncStatus_SCRIPT_SCOPE_SYNC_STATUS_PENDING ||
				state.GetScopeSync().GetGateReason() != resource.ScriptScopeGateReason_SCRIPT_SCOPE_GATE_REASON_NOT_READY ||
				state.GetHeadContentScopeSync().GetSyncStatus() != resource.ScriptScopeSyncStatus_SCRIPT_SCOPE_SYNC_STATUS_CONFIRMED {
				t.Fatal("publish ACK did not separate pending resource from confirmed exact content")
			}
		}
		readReceipt("RESOURCE_STATE:" + resourceID)
		readDefinition(true)
		return draft
	}
	firstText, secondText := "{\r\n \"内容\": \"A\"\r\n}\r\n ", "{\r\n \"内容\": \"B\"\r\n}\r\n "
	first := makeScript("C1", firstText, 1, true)
	t.Log("PASS real source rollback, transaction outbox/receipt and bounded by-name projection")
	if verifyProjection {
		management := manage.NewScopeManagementServiceClient(authDirect)
		setEnabled := func(enabled bool) {
			t.Helper()
			current, err := management.GetManagedScope(adminCtx, &manage.GetManagedScopeRequest{Name: name})
			if err != nil {
				t.Fatal("get real current platform scope item", err)
			}
			_, err = management.ChangeManagedScope(adminCtx, &manage.ChangeManagedScopeRequest{OperationId: uuid.NewString(),
				ExpectedRevision: proto.Int64(current.GetRevision()), Reason: "read projection acceptance",
				Change: &manage.ScopeChange{Change: &manage.ScopeChange_SetEnabled{SetEnabled: &manage.SetScopeEnabled{Name: name, Enabled: proto.Bool(enabled)}}}})
			if err != nil {
				t.Fatal("change real platform availability", err)
			}
		}
		for _, probe := range []struct {
			enabled bool
			reason  resource.ScriptScopeGateReason
		}{
			{true, resource.ScriptScopeGateReason_SCRIPT_SCOPE_GATE_REASON_READY},
			{false, resource.ScriptScopeGateReason_SCRIPT_SCOPE_GATE_REASON_PLATFORM_DISABLED},
			{true, resource.ScriptScopeGateReason_SCRIPT_SCOPE_GATE_REASON_READY},
		} {
			setEnabled(probe.enabled)
			out, err := query.NewScriptQueryServiceClient(app).GetScriptPublication(reviewerCtx, &query.GetScriptPublicationRequest{ResourceId: resourceID})
			if err != nil || out.GetScopeSync().GetGateReason() != probe.reason || out.GetScopeSync().GetConfirmedSourceRevision() != out.GetScopeSync().GetSourceRevision() ||
				out.GetHeadContentScopeSync().GetLastAttemptAt() == nil {
				t.Fatal("publication gate disagrees with independently changed Auth platform enablement", err, out.GetScopeSync().GetGateReason())
			}
			own, err := authors.GetOwnScriptResource(ownerCtx, &query.GetScriptResourceRequest{ResourceId: resourceID})
			if err != nil || own.GetScopeSync().GetGateReason() != probe.reason ||
				own.GetLatestVersion().GetContentScopeSync().GetSyncStatus() != resource.ScriptScopeSyncStatus_SCRIPT_SCOPE_SYNC_STATUS_CONFIRMED {
				t.Fatal("owner detail missed matching resource/exact content sync status", err)
			}
		}
		t.Log("PASS real publish ACK and management Detail distinguish source confirmation, content confirmation and Auth platform disablement")
	}

	created := appAPI.call(http.MethodPost, "/v1/applications", ownerToken, map[string]any{"name": "UC053_ScriptAuthorization"})
	appID := uc033String(t, created, "id")
	if ownerID == reviewer.authID {
		t.Fatal("reviewer and owner must be distinct")
	}
	path := "/v1/applications/" + appID
	e2eApproveApplicationProfile(t, ctx, app, appID, ownerToken, reviewerToken)
	callback := "https://www.whut.edu.cn/uc053-oauth-callback"
	createDraft := func(label, scriptVersion string, required bool) *appver.UpdateApplicationVersionResponse {
		t.Helper()
		scopes := versionScopeFixture([]string{"openid"}, []string{"offline_access", "items.read"})
		if required {
			scopes.Required = append(scopes.Required, scriptScopeFixture(resourceID, scriptVersion))
		} else {
			scopes.Optional = append(scopes.Optional, scriptScopeFixture(resourceID, scriptVersion))
		}
		draft, err := appver.NewApplicationVersionClient(app).CreateApplicationVersion(ownerCtx, &appver.CreateApplicationVersionRequest{
			ApplicationId: appID, VersionLabel: label, LaunchUrl: "https://reviewable.e2e.edu/uc053/",
			RpcApiMinVersion: 1, RpcApiMaxVersionExclusive: 2, Scopes: scopes,
			OauthRedirects: &appver.OAuthRedirectConfiguration{ConfidentialRedirectUris: []string{callback}},
		})
		if err != nil {
			t.Fatal("create App version with exact script declaration", err)
		}
		uc053AssertScopeRoundtrip(t, scopes, draft.GetRequiredScopes(), draft.GetOptionalScopes(), draft.GetScriptReferences().GetItems())
		versions := appver.NewApplicationVersionClient(app)
		changed, err := versions.UpdateApplicationVersion(ownerCtx, &appver.UpdateApplicationVersionRequest{
			ApplicationId: appID, VersionId: draft.GetVersionId(), ExpectedRevision: draft.GetRevision(),
			Replacement: &appver.DraftApplicationVersionReplacement{
				VersionLabel: label + "-edited", LaunchUrl: "https://reviewable.e2e.edu/uc053/",
				RpcApiMinVersion: 1, RpcApiMaxVersionExclusive: 2, Scopes: scopes,
				OauthRedirects: &appver.OAuthRedirectConfiguration{ConfidentialRedirectUris: []string{callback}},
			},
		})
		if err != nil {
			t.Fatal("replace typed declarations", err)
		}
		uc053AssertScopeRoundtrip(t, scopes, changed.GetRequiredScopes(), changed.GetOptionalScopes(), changed.GetScriptReferences().GetItems())
		owned, err := versions.GetApplicationVersion(ownerCtx, &appver.GetApplicationVersionRequest{ApplicationId: appID, VersionId: draft.GetVersionId()})
		if err != nil {
			t.Fatal("read owner typed declarations", err)
		}
		refs := make([]*appver.ScriptReference, 0, len(owned.GetVersion().GetScriptReferences()))
		for _, dependency := range owned.GetVersion().GetScriptReferences() {
			refs = append(refs, dependency.GetReference())
		}
		uc053AssertScopeRoundtrip(t, scopes, owned.GetVersion().GetRequiredScopes(), owned.GetVersion().GetOptionalScopes(), refs)
		return changed
	}
	createDraft("required-probe", first.GetVersionId(), true)
	t.Log("PASS typed Scope roundtrip covers both classifications through create, update and owner detail")
	newBinding := func(label, scriptVersion string) string {
		draft := createDraft(label, scriptVersion, false)
		version := draft.GetVersionId()
		reviewPath := path + "/versions/" + version + "/reviews"
		submitted := appAPI.call(http.MethodPost, reviewPath, ownerToken, map[string]any{"expectedRevision": fmt.Sprint(draft.GetRevision())})
		reviewID := uc033NestedString(t, submitted, "review", "reviewId")
		appAPI.call(http.MethodPost, reviewPath+"/"+reviewID+"/decision", reviewerToken, map[string]any{
			"outcome": "APPROVE", "expectedPolicyVersion": "app-version-review-v3",
			"confirmedCheckIds": []string{"content-policy-reviewed", "launch-url-content-reviewed", "requested-access-reviewed", "oauth-redirects-reviewed"},
		})
		return version
	}
	firstApp := newBinding("1.0.0", first.GetVersionId())
	registration := appAPI.call(http.MethodPost, path+"/oauth-registrations/OAUTH_CHANNEL_STABLE/clients", ownerToken, map[string]any{"type": "OAUTH_CLIENT_TYPE_CONFIDENTIAL_SECRET"})
	clientID := uc033NestedString(t, registration, "registration", "confidentialClient", "clientId")
	clientSecret := uc033String(t, registration, "clientSecret")
	appAPI.call(http.MethodPost, path+"/oauth-registrations/OAUTH_CHANNEL_TEST/clients", ownerToken, map[string]any{"type": "OAUTH_CLIENT_TYPE_CONFIDENTIAL_SECRET"})
	testPub := appAPI.call(http.MethodPut, path+"/publications/1/test-slot", ownerToken, map[string]any{"versionId": firstApp})
	stableRevision := uc033NestedString(t, testPub, "publication", "revision")
	setStable := func(version string) {
		t.Helper()
		result := appAPI.call(http.MethodPut, path+"/publications/1/stable-slot", ownerToken,
			map[string]any{"versionId": version, "expectedPublicationRevision": stableRevision})
		stableRevision = uc033NestedString(t, result, "publication", "revision")
	}
	setStable(firstApp)
	oauth := newUC033OAuthClient(t, ctx, os.Getenv(uc033AuthHTTPEnv), callback, clientID, clientSecret, ownerSession, os.Getenv(uc033RoutePolicyDigestEnv), os.Getenv(uc033AuthClockFileEnv))
	oauth.portalSession()
	tokens1 := uc053Consent(t, oauth, authDB, name, first.GetDigest(), true)
	if !uc053HasScope(tokens1, name) {
		t.Fatal("real Auth consent did not grant the C1 scope")
	}
	issuerRPC := delegation.NewOAuthDelegationServiceClient(appCaller)
	executor := dist.NewScriptExecutionServiceClient(app)
	distribution := dist.NewScriptDistributionServiceClient(app)
	issue := func(token, applicationVersion string, scriptVersion *ver.ScriptVersion) (string, error) {
		t.Helper()
		oauth.refreshClock()
		out, err := issuerRPC.IssueScriptExecutionContext(metadata.AppendToOutgoingContext(ctx, "x-iwut-access-token", token),
			&delegation.IssueScriptExecutionContextRequest{ScopeName: name, ResourceRef: resourceRef,
				ApplicationVersionId: applicationVersion, VersionId: scriptVersion.GetVersionId()})
		return out.GetDelegationToken(), err
	}
	selector := func(vers string, sv *ver.ScriptVersion) *dist.GetScriptExecutionContentRequest {
		return &dist.GetScriptExecutionContentRequest{ApplicationId: appID, ApplicationVersionId: vers, ResourceId: resourceID, VersionId: sv.GetVersionId()}
	}
	read := func(proof string, req *dist.GetScriptExecutionContentRequest, text string) {
		t.Helper()
		out, err := executor.GetScriptExecutionContent(metadata.AppendToOutgoingContext(ctx, "x-iwut-delegation", proof), req)
		if err != nil || out.GetContentText() != text || !uc053DigestMatches(out.GetDigest(), text) || out.GetByteLength() != int64(len(text)) {
			t.Fatalf("real signed body did not match exact UTF-8 bytes: %v", err)
		}
	}
	firstProof, err := issue(tokens1.access, firstApp, first)
	if err != nil {
		t.Fatal("real Auth issues C1 proof", err)
	}
	read(firstProof, selector(firstApp, first), firstText)
	for _, sessionCtx := range []context.Context{ownerCtx, metadata.AppendToOutgoingContext(ctx, "x-iwut-session", ownerSession)} {
		if body, err := executor.GetScriptExecutionContent(sessionCtx, selector(firstApp, first)); body != nil || status.Code(err) != codes.Unauthenticated {
			t.Fatal("ordinary Session/USER authenticated a protected body", err)
		}
	}
	independent := func(sv *ver.ScriptVersion, text string) {
		t.Helper()
		out, err := distribution.GetPublishedScriptContent(readerCtx,
			&dist.GetPublishedScriptContentRequest{ResourceId: resourceID, VersionId: sv.GetVersionId(), ExpectedDigest: sv.GetDigest()})
		if err != nil || out.GetContentText() != text || !uc053DigestMatches(out.GetDigest(), text) {
			t.Fatal("real USER independent exact download", err)
		}
	}
	independent(first, firstText)
	t.Log("PASS real OAuth C1 consent, Auth proof, exact protected bytes and Session refusal; real USER independent download")

	second := makeScript("C2", secondText, 2, false)
	secondApp := newBinding("2.0.0", second.GetVersionId())
	setStable(secondApp)
	assertDenied := func(token, version string, script *ver.ScriptVersion) {
		t.Helper()
		if proof, err := issue(token, version, script); proof != "" || status.Code(err) != codes.PermissionDenied && status.Code(err) != codes.Unauthenticated {
			t.Fatalf("out-of-ceiling proof issued or unexpected failure: %v", err)
		}
	}
	assertDenied(tokens1.access, secondApp, second)
	refresh1 := uc053Refresh(t, oauth, tokens1.refresh)
	if uc053HasScope(refresh1, name) || !uc053HasScope(refresh1, "items.read") {
		t.Fatal("old refresh failed optional fallback or expanded its ceiling")
	}
	assertDenied(refresh1.access, secondApp, second)
	tokens2 := uc053Consent(t, oauth, authDB, name, second.GetDigest(), true)
	if !uc053HasScope(tokens2, name) {
		t.Fatal("real Auth did not separately consent to C2")
	}
	assertDenied(tokens1.access, secondApp, second)
	refresh2 := uc053Refresh(t, oauth, refresh1.refresh)
	if uc053HasScope(refresh2, name) {
		t.Fatal("consent to C2 expanded older refresh family")
	}
	assertDenied(refresh2.access, secondApp, second)
	proof2, err := issue(tokens2.access, secondApp, second)
	if err != nil {
		t.Fatal("new grant did not permit C2", err)
	}
	read(proof2, selector(secondApp, second), secondText)
	if result, err := executor.GetScriptExecutionContent(metadata.AppendToOutgoingContext(ctx, "x-iwut-delegation", proof2), selector(secondApp, first)); result != nil || status.Code(err) != codes.NotFound {
		t.Fatal("C2 proof accepted a C1 selector", err)
	}
	independent(first, firstText)
	t.Log("PASS C2 requires separate consent; C1 access and refresh ceilings did not expand after new grant")

	proof2, err = issue(tokens2.access, secondApp, second)
	if err != nil {
		t.Fatal("issue immediately before suspend", err)
	}
	_, err = pub.NewScriptPublicationServiceClient(app).SuspendScriptDistribution(reviewerCtx, &pub.SuspendScriptDistributionRequest{
		ResourceId: resourceID, Command: &pub.ScriptAvailabilityInput{ExpectedAvailabilityRevision: 1, Reason: "UC053 optional suspension"},
	})
	if err != nil {
		t.Fatal("suspend optional resource", err)
	}
	if body, err := executor.GetScriptExecutionContent(metadata.AppendToOutgoingContext(ctx, "x-iwut-delegation", proof2), selector(secondApp, second)); body != nil || status.Code(err) != codes.NotFound {
		t.Fatal("preexisting proof returned paused body", err)
	}
	readReceipt("RESOURCE_STATE:" + resourceID)
	readDefinition(false)
	if verifyProjection {
		state, err := query.NewScriptQueryServiceClient(app).GetScriptPublication(reviewerCtx, &query.GetScriptPublicationRequest{ResourceId: resourceID})
		if err != nil || state.GetScopeSync().GetGateReason() != resource.ScriptScopeGateReason_SCRIPT_SCOPE_GATE_REASON_DISTRIBUTION_SUSPENDED {
			t.Fatal("paused distribution not distinct from platform disablement", err)
		}
	}
	paused := uc053Consent(t, oauth, authDB, name, second.GetDigest(), false)
	if uc053HasScope(paused, name) || !uc053HasScope(paused, "openid") || !uc053HasScope(paused, "items.read") ||
		oauth.userInfo(paused.access) != http.StatusOK {
		t.Fatal("paused optional scope blocked ordinary OAuth or appeared in token")
	}
	assertDenied(paused.access, secondApp, second)
	t.Log("PASS optional suspension leaves other OAuth scopes usable and cannot yield protected content")
}

type uc053Tokens struct {
	access  string
	refresh string
	scopes  []string
}

func uc053HasScope(tokens uc053Tokens, name string) bool { return slices.Contains(tokens.scopes, name) }

func uc053Token(t *testing.T, o *uc033OAuthClient, fields url.Values) uc053Tokens {
	t.Helper()
	code, _, body := o.request(http.MethodPost, "/token", fields.Encode(), "application/x-www-form-urlencoded", o.basicAuth())
	var out struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Scope   string `json:"scope"`
	}
	if code != http.StatusOK || json.Unmarshal(body, &out) != nil || out.Access == "" || out.Refresh == "" {
		t.Fatalf("real Auth token exchange or refresh failed: status %d", code)
	}
	return uc053Tokens{access: out.Access, refresh: out.Refresh, scopes: strings.Fields(out.Scope)}
}

func uc053Refresh(t *testing.T, o *uc033OAuthClient, refresh string) uc053Tokens {
	t.Helper()
	o.refreshClock()
	return uc053Token(t, o, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
}

func uc053Consent(t *testing.T, o *uc033OAuthClient, db *m.Database, script, digest string, grantScript bool) uc053Tokens {
	t.Helper()
	o.refreshClock()
	search := o.authorizeQuery()
	search.Set("scope", search.Get("scope")+" "+script)
	cookie := http.Header{"Cookie": {o.cookie}}
	statusCode, _, page := o.request(http.MethodGet, "/authorize?"+search.Encode(), "", "", cookie)
	if statusCode != http.StatusOK {
		t.Fatalf("real Auth authorize %d: %s", statusCode, page)
	}
	field := func(name string) string {
		match := regexp.MustCompile(`name="` + name + `" value="([^"]+)"`).FindSubmatch(page)
		if len(match) != 2 {
			t.Fatalf("missing consent field %q", name)
		}
		return string(match[1])
	}
	interaction := field("interaction")
	checkable := bytes.Contains(page, []byte(`name="scope" value="`+script+`"`))
	if checkable != grantScript {
		t.Fatal("script checkbox did not match current availability")
	}
	bindingList := "scriptbindings"
	var unavailable any = bson.M{"$ne": true}
	if !grantScript {
		bindingList = "unavailablebindings"
		unavailable = true
	}
	filter := bson.M{"_id": interaction, "data.presentation.id": field("presentation"),
		"data.presentation." + bindingList: bson.M{"$elemMatch": bson.M{"scopename": script, "digest": digest, "unavailable": unavailable}}}
	if err := db.Collection("auth_oauth_interactions").FindOne(o.ctx, filter).Err(); err != nil {
		t.Fatal("real Auth consent presentation did not bind exact current digest", err)
	}
	selected := []string{"openid", "offline_access", "items.read"}
	if grantScript {
		selected = append(selected, script)
	}
	values := url.Values{"interaction": {interaction}, "csrf": {field("csrf")}, "presentation": {field("presentation")}, "decision": {"approve"}, "scope": selected}
	cookie.Set("Origin", "https://auth.example.test")
	statusCode, headers, body := o.request(http.MethodPost, "/portal/interactions/"+interaction+"/confirm", values.Encode(), "application/x-www-form-urlencoded", cookie)
	if statusCode != http.StatusSeeOther {
		t.Fatalf("real Auth consent confirmation %d: %s", statusCode, body)
	}
	callback, err := url.Parse(headers.Get("Location"))
	if err != nil || callback.Query().Get("state") != search.Get("state") || callback.Query().Get("code") == "" {
		t.Fatal("invalid real Auth consent callback")
	}
	return uc053Token(t, o, url.Values{
		"grant_type": {"authorization_code"}, "code": {callback.Query().Get("code")}, "redirect_uri": {o.callback}, "code_verifier": {o.verifier},
	})
}

func uc053DigestMatches(digest, text string) bool {
	sum := sha256.Sum256([]byte(text))
	return digest == hex.EncodeToString(sum[:])
}

func uc053AssertSourceRollback(t *testing.T, ctx context.Context, db *m.Database, resourceID string, submit func() error) {
	t.Helper()
	const collection = "script_scope_operations"
	var options struct {
		Options struct {
			Validator bson.M `bson:"validator"`
		} `bson:"options"`
	}
	cursor, err := db.ListCollections(ctx, bson.M{"name": collection})
	if err != nil || !cursor.Next(ctx) {
		t.Fatal("read existing outbox validator", err)
	}
	if err := cursor.Decode(&options); err != nil || len(options.Options.Validator) == 0 {
		t.Fatal("decode outbox validator", err)
	}
	_ = cursor.Close(ctx)
	update := func(in any) error {
		return db.RunCommand(ctx, bson.D{{Key: "collMod", Value: collection}, {Key: "validator", Value: in}}).Err()
	}
	if err := update(bson.M{"$and": bson.A{options.Options.Validator, bson.M{"target.resourceid": bson.M{"$ne": resourceID}}}}); err != nil {
		t.Fatal("install isolated fault at outbox insertion", err)
	}
	rollbackErr := submit()
	if err := update(options.Options.Validator); err != nil {
		t.Fatal("restore outbox schema", err)
	}
	if code := status.Code(rollbackErr); code != codes.Internal && code != codes.Unavailable {
		t.Fatalf("fault did not abort script submission: %v", rollbackErr)
	}
	for _, probe := range []struct {
		name   string
		filter bson.M
	}{
		{"script_scope_sources", bson.M{"_id": "RESOURCE_STATE:" + resourceID}},
		{collection, bson.M{"target.resourceid": resourceID}},
		{"script_reviews", bson.M{"resourceId": resourceID}},
	} {
		rows, err := db.Collection(probe.name).CountDocuments(ctx, probe.filter)
		if err != nil || rows != 0 {
			t.Fatal(fmt.Sprintf("outbox fault left %d persisted rows in %s: %v", rows, probe.name, err))
		}
	}
}

func uc053AssertScopeRoundtrip(t *testing.T, expected *appver.ApplicationScopeDeclarations, required, optional []string, refs []*appver.ScriptReference) {
	t.Helper()
	byName := make(map[string]*appver.ScriptReference, len(refs))
	for _, ref := range refs {
		byName["script."+ref.GetScriptResourceId()] = ref
	}
	restore := func(names []string) []*appver.ApplicationScopeDeclaration {
		out := make([]*appver.ApplicationScopeDeclaration, 0, len(names))
		for _, name := range names {
			if ref := byName[name]; ref != nil {
				out = append(out, scriptScopeFixture(ref.GetScriptResourceId(), ref.GetScriptVersionId()))
				delete(byName, name)
			} else if strings.HasPrefix(name, "script.") {
				t.Fatalf("typed name lacks exact script reference: %s", name)
			} else {
				out = append(out, versionScopeFixture([]string{name}, nil).Required[0])
			}
		}
		return out
	}
	actual := &appver.ApplicationScopeDeclarations{Required: restore(required), Optional: restore(optional)}
	ordered := proto.CloneOf(expected)
	key := func(item *appver.ApplicationScopeDeclaration) string {
		if script := item.GetScript(); script != nil {
			return script.GetScopeName()
		}
		return item.GetScopeName()
	}
	for _, list := range [][]*appver.ApplicationScopeDeclaration{ordered.Required, ordered.Optional} {
		sort.Slice(list, func(a, b int) bool { return key(list[a]) < key(list[b]) })
	}
	if len(byName) != 0 || !proto.Equal(actual, ordered) {
		t.Fatal("create, update or owner detail could not restore exact typed declarations")
	}
}
