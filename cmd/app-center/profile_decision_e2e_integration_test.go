package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	applicationv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application"
	reviewv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_profile_review"
	queryv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_profile_review_query"
	profilev1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_profile_revision"
	actorv1 "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/profile_review_actor_handle"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go.mongodb.org/mongo-driver/v2/bson"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"iwut-app-center/internal/adapter/transport"
	"iwut-app-center/internal/config"
)

func TestE2E_UCAPP016_BR_PRF_023_032_ProfileDecision(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	_, database := e2eIsolatedDatabase(t, ctx, true)
	key, keyPath := e2eIdentity(t)
	adminToken := e2eSignIdentity(t, key, "profile-admin", "APPROVED")
	reviewerToken := e2eSignReviewerIdentity(t, key, "profile-reviewer", "app.profile.review")
	versionReviewerToken := e2eSignReviewerIdentity(t, key, "version-reviewer", "app.version.review")
	conflictToken := e2eSignReviewerIdentity(t, key, "profile-admin", "app.profile.review")
	addresses := e2eReserveAddresses(t, 2)
	httpAddress, grpcAddress := addresses[0], addresses[1]
	actorDirectory := &profileReviewActorE2EServer{}
	authAddress := startProfileReviewActorE2EServer(t, actorDirectory)
	configuration, err := config.Load(e2eEnvironment(map[string]string{
		config.MongoURIEnv: os.Getenv(mongoIntegrationURIEnv), config.MongoDatabaseEnv: database.Name(),
		config.HTTPAddrEnv: httpAddress, config.GRPCAddrEnv: grpcAddress,
		config.IdentityIssuerEnv: e2eIssuer, config.IdentityAudienceEnv: e2eAudience, config.IdentityPublicKeysEnv: e2eKeyID + "=" + keyPath,
		config.AuthScopeCatalogTargetEnv: authAddress, config.ProfileReviewActorHandlesEnabledEnv: "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	resolver := &catalogE2EDNSResolver{}
	app, cleanup, err := wireAppWithResolver(configuration, resolver)
	if err != nil {
		t.Fatal(err)
	}
	runDone := make(chan struct{})
	var runErr error
	go func() { runErr = app.Run(); close(runDone) }()
	t.Cleanup(func() {
		if e := app.Stop(); e != nil {
			t.Error(e)
		}
		select {
		case <-runDone:
		case <-time.After(15 * time.Second):
			t.Error("app did not stop")
		}
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			t.Error(runErr)
		}
		cleanup()
	})
	e2eWaitForHTTPListener(t, ctx, httpAddress, runDone, &runErr)
	connection := e2eDialGRPC(t, ctx, grpcAddress, runDone, &runErr)
	t.Cleanup(func() { _ = connection.Close() })
	client := profilev1.NewApplicationProfileRevisionClient(connection)
	adminCtx := metadata.NewOutgoingContext(ctx, metadata.Pairs(transport.IdentityHeader, adminToken))
	createApp := func(name string) string {
		t.Helper()
		code, body := e2eHTTPCreate(t, httpAddress, adminToken, name)
		var app applicationv1.CreateApplicationResponse
		if code != 201 || protojson.Unmarshal(body, &app) != nil {
			t.Fatalf("create app: %d %s", code, body)
		}
		return app.GetId()
	}
	reviewClient := reviewv1.NewApplicationProfileReviewClient(connection)
	reviewerCtx := metadata.NewOutgoingContext(ctx, metadata.Pairs(transport.IdentityHeader, reviewerToken))
	makeSubmission := func(appID, name string) *reviewv1.SubmitApplicationProfileRevisionReviewResponse {
		t.Helper()
		draft, err := client.CreateApplicationProfileRevision(adminCtx, &profilev1.CreateApplicationProfileRevisionRequest{ApplicationId: appID, Profile: &profilev1.ApplicationProfileContent{DisplayName: name, Description: structpb.NewNullValue(), Icon: structpb.NewNullValue()}})
		if err != nil {
			t.Fatal(err)
		}
		result, err := reviewClient.SubmitApplicationProfileRevisionReview(adminCtx, &reviewv1.SubmitApplicationProfileRevisionReviewRequest{ApplicationId: appID, ProfileRevisionId: draft.ProfileRevisionId, Command: &reviewv1.SubmitApplicationProfileRevisionReviewCommand{ExpectedRevision: 1}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	appID := createApp("Profile_Decision")
	submitted := makeSubmission(appID, "Published")
	request := &reviewv1.DecideApplicationProfileRevisionReviewRequest{ApplicationId: appID, ProfileRevisionId: submitted.ProfileRevision.ProfileRevisionId, ProfileReviewId: submitted.Review.ProfileReviewId, Command: &reviewv1.DecideApplicationProfileRevisionReviewCommand{ExpectedProfileRevisionRevision: 2, ExpectedCurrentPublishedProfileRevisionId: structpb.NewNullValue(), ExpectedPolicyVersion: "app-profile-review-v1", Outcome: reviewv1.ProfileReviewDecisionAction_APPROVE, ConfirmedCheckIds: []string{"icon-content-reviewed", "content-policy-reviewed"}}}
	queryClient := queryv1.NewApplicationProfileReviewQueryServiceClient(connection)
	queryRequest := &queryv1.GetApplicationProfileReviewRequest{ApplicationId: appID, ProfileRevisionId: request.ProfileRevisionId, ProfileReviewId: request.ProfileReviewId}
	detail, err := queryClient.GetApplicationProfileReview(reviewerCtx, queryRequest)
	if err != nil {
		t.Fatal(err)
	}
	if detail.GetReviewPolicy().GetVersion() != "app-profile-review-v1" || len(detail.GetReviewPolicy().GetRequiredCheckDefinitions()) != 2 {
		t.Fatal("missing bound formal Profile policy")
	}
	for i, d := range detail.GetReviewPolicy().GetRequiredCheckDefinitions() {
		if d.GetId() != detail.GetReviewPolicy().GetRequiredCheckIds()[i] || d.GetTitle() == "" || d.GetDescription() == "" {
			t.Fatal("incomplete Profile definitions")
		}
	}
	if _, ok := detail.GetCurrentPublishedProfile().GetState().(*queryv1.CurrentPublishedProfileForReview_None); !ok {
		t.Fatal("first publication missing explicit NONE")
	}
	if _, err = queryClient.GetApplicationProfileReview(metadata.NewOutgoingContext(ctx, metadata.Pairs(transport.IdentityHeader, versionReviewerToken)), queryRequest); status.Code(err) != codes.PermissionDenied {
		t.Fatal("version permission leaked profile detail", err)
	}
	checkHTTPDetail := func(token string, want int, expected *queryv1.CurrentPublishedProfileForReview) {
		t.Helper()
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+httpAddress+"/v1/applications/"+appID+"/profile-revisions/"+queryRequest.ProfileRevisionId+"/reviews/"+queryRequest.ProfileReviewId, nil)
		if e != nil {
			t.Fatal(e)
		}
		if token != "" {
			req.Header.Set(transport.IdentityHeader, token)
		}
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		body, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != want || res.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("detail HTTP %d %s %v", res.StatusCode, body, e)
		}
		if want == 200 {
			var decoded queryv1.ApplicationProfileReviewDetail
			if e = protojson.Unmarshal(body, &decoded); e != nil || !proto.Equal(decoded.CurrentPublishedProfile, expected) || !proto.Equal(decoded.ReviewPolicy, detail.ReviewPolicy) || strings.Contains(string(body), `"currentPolicy"`) || !strings.Contains(string(body), `"reviewPolicy"`) {
				t.Fatalf("profile projection protocol mismatch %s %v", body, e)
			}
		}
	}
	checkHTTPDetail(reviewerToken, 200, detail.CurrentPublishedProfile)
	checkHTTPDetail("", 401, nil)
	checkHTTPDetail(versionReviewerToken, 403, nil)
	commandJSON := `{"expectedProfileRevisionRevision":"2","expectedCurrentPublishedProfileRevisionId":null,"expectedPolicyVersion":"app-profile-review-v1","outcome":"APPROVE","confirmedCheckIds":["icon-content-reviewed","content-policy-reviewed"]}`
	decideHTTP := func(token, query, payload string) (int, string, []byte) {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+httpAddress+"/v1/applications/"+appID+"/profile-revisions/"+request.ProfileRevisionId+"/reviews/"+request.ProfileReviewId+"/decision"+query, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set(transport.IdentityHeader, token)
		}
		r.Header.Set("If-Match", `"999"`)
		res, err := (&http.Client{Timeout: 10 * time.Second}).Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("profile decision HTTP status/cache=%d/%q", res.StatusCode, res.Header.Get("Cache-Control"))
		}
		return res.StatusCode, res.Header.Get("ETag"), body
	}
	for _, tc := range []struct {
		token, query, payload, reason string
		code                          int
	}{
		{"", "?private", "{private", transport.ReasonReviewerIdentityRequired, 401},
		{"private", "", "{private", transport.ReasonInvalidReviewerIdentity, 401},
		{adminToken, "", commandJSON, transport.ReasonApplicationProfileReviewPermissionRequired, 403},
		{versionReviewerToken, "", commandJSON, transport.ReasonApplicationProfileReviewPermissionRequired, 403},
		{conflictToken, "", commandJSON, transport.ReasonApplicationProfileReviewConflictOfInterest, 403},
		{reviewerToken, "?outcome=APPROVE", commandJSON, transport.ReasonInvalidApplicationProfileReviewDecision, 400},
		{reviewerToken, "", strings.Replace(commandJSON, `"outcome":"APPROVE"`, `"outcome":"APPROVE","decidedBy":"private"`, 1), transport.ReasonInvalidApplicationProfileReviewDecision, 400},
		{reviewerToken, "", strings.Replace(commandJSON, `"expectedProfileRevisionRevision":"2"`, `"expectedProfileRevisionRevision":"1"`, 1), transport.ReasonApplicationProfileRevisionConflict, 409},
		{reviewerToken, "", strings.Replace(commandJSON, `"expectedCurrentPublishedProfileRevisionId":null,`, "", 1), transport.ReasonInvalidApplicationProfileReviewDecision, 400},
		{reviewerToken, "", strings.Replace(commandJSON, `"expectedCurrentPublishedProfileRevisionId":null`, `"expectedCurrentPublishedProfileRevisionId":"01995000-0000-7000-8000-000000000999"`, 1), transport.ReasonApplicationProfilePublicationConflict, 409},
		{reviewerToken, "", strings.Replace(commandJSON, `"app-profile-review-v1"`, `"unknown"`, 1), transport.ReasonProfileReviewPolicyMismatch, 409},
		{reviewerToken, "", strings.Replace(commandJSON, `["icon-content-reviewed","content-policy-reviewed"]`, `["content-policy-reviewed"]`, 1), transport.ReasonProfileReviewChecksIncomplete, 400},
	} {
		code, _, body := decideHTTP(tc.token, tc.query, tc.payload)
		if code != tc.code || !bytes.Contains(body, []byte(tc.reason)) || bytes.Contains(body, []byte("private")) {
			t.Fatalf("want%d/%s got%d %s", tc.code, tc.reason, code, body)
		}
	}
	// Native gRPC enforces the same independent Reviewer capability and pointer presence.
	if _, err = reviewClient.DecideApplicationProfileRevisionReview(ctx, request); status.Code(err) != codes.Unauthenticated {
		t.Fatal(err)
	}
	if _, err = reviewClient.DecideApplicationProfileRevisionReview(metadata.NewOutgoingContext(ctx, metadata.Pairs(transport.IdentityHeader, versionReviewerToken)), request); status.Code(err) != codes.PermissionDenied {
		t.Fatal(err)
	}
	// The actual generated client must bind all three path IDs and encode only command.
	httpClient, err := khttp.NewClient(ctx, khttp.WithEndpoint("http://"+httpAddress))
	if err != nil {
		t.Fatal(err)
	}
	defer httpClient.Close()
	generated := reviewv1.NewApplicationProfileReviewHTTPClient(httpClient)
	headers := http.Header{transport.IdentityHeader: []string{reviewerToken}, "If-Match": []string{`"999"`}}
	approved, err := generated.DecideApplicationProfileRevisionReview(ctx, request, khttp.Header(&headers))
	if err != nil {
		t.Fatal(err)
	}
	if headers.Get("Cache-Control") != "private, no-store" || headers.Get("ETag") != `"3"` || approved.ProfileRevision.ReviewStatus != "APPROVED" || approved.ProfileRevision.Revision != 3 || approved.Review.Status != "APPROVED" || approved.CurrentPublishedProfileRevisionId.GetStringValue() != request.ProfileRevisionId || approved.ProfileRevision.UpdatedBy != "profile-reviewer" || approved.ProfileRevision.CreatedBy != "profile-admin" || approved.Review.SubmittedBy != "profile-admin" {
		t.Fatalf("approved %v etag %s", approved, headers.Get("ETag"))
	}
	decision := approved.Review.Decision.GetStructValue().Fields
	if decision["outcome"].GetStringValue() != "APPROVED" || decision["policyVersion"].GetStringValue() != "app-profile-review-v1" || decision["confirmedCheckIds"].GetListValue().Values[0].GetStringValue() != "content-policy-reviewed" || decision["reason"].GetKind() == nil || decision["decidedBy"].GetStringValue() != "profile-reviewer" {
		t.Fatal(decision)
	}
	if _, err = reviewClient.DecideApplicationProfileRevisionReview(reviewerCtx, request); status.Code(err) != codes.Aborted {
		t.Fatalf("repeat=%v", err)
	}
	// REJECT uses no publication precondition and retains prior publication. Raw reason is immutable.
	second := makeSubmission(appID, "Rejected")
	queryRequest.ProfileRevisionId = second.ProfileRevision.ProfileRevisionId
	queryRequest.ProfileReviewId = second.Review.ProfileReviewId
	detail, err = queryClient.GetApplicationProfileReview(reviewerCtx, queryRequest)
	if err != nil {
		t.Fatal(err)
	}
	if detail.GetCurrentPublishedProfile().GetPublished().GetProfileRevisionId() != approved.ProfileRevision.ProfileRevisionId || detail.GetCurrentPublishedProfile().GetPublished().GetDisplayName() != "Published" {
		t.Fatal("replacement preview wrong")
	}
	checkHTTPDetail(reviewerToken, 200, detail.CurrentPublishedProfile)
	reason := "Cafe\u0301 policy mismatch"
	request.ProfileRevisionId = second.ProfileRevision.ProfileRevisionId
	request.ProfileReviewId = second.Review.ProfileReviewId
	request.Command = &reviewv1.DecideApplicationProfileRevisionReviewCommand{ExpectedProfileRevisionRevision: 2, ExpectedPolicyVersion: "app-profile-review-v1", Outcome: reviewv1.ProfileReviewDecisionAction_REJECT, Reason: &reason}
	var decisionHeaders metadata.MD
	rejected, err := reviewClient.DecideApplicationProfileRevisionReview(reviewerCtx, request, grpc.Header(&decisionHeaders))
	if err != nil {
		t.Fatal(err)
	}
	if values := decisionHeaders.Get("cache-control"); len(values) != 1 || values[0] != "private, no-store" {
		t.Fatalf("profile decision gRPC cache=%q", values)
	}
	if rejected.ProfileRevision.ReviewStatus != "REJECTED" || rejected.ProfileRevision.Revision != 3 || rejected.Review.Decision.GetStructValue().Fields["reason"].GetStringValue() != reason || rejected.CurrentPublishedProfileRevisionId.GetStringValue() != approved.ProfileRevision.ProfileRevisionId {
		t.Fatal(rejected)
	}
	// A later draft has a fresh identity/sequence and cannot mutate terminal history.
	third := makeSubmission(appID, "Next")
	if third.ProfileRevision.Sequence != 3 || third.ProfileRevision.ProfileRevisionId == rejected.ProfileRevision.ProfileRevisionId {
		t.Fatal(third)
	}
	// An explicit string publication precondition can replace the old approved record.
	request.ProfileRevisionId = third.ProfileRevision.ProfileRevisionId
	request.ProfileReviewId = third.Review.ProfileReviewId
	request.Command = &reviewv1.DecideApplicationProfileRevisionReviewCommand{ExpectedProfileRevisionRevision: 2, ExpectedCurrentPublishedProfileRevisionId: structpb.NewStringValue(approved.ProfileRevision.ProfileRevisionId), ExpectedPolicyVersion: "app-profile-review-v1", Outcome: reviewv1.ProfileReviewDecisionAction_APPROVE, ConfirmedCheckIds: []string{"content-policy-reviewed", "icon-content-reviewed"}}
	next, err := reviewClient.DecideApplicationProfileRevisionReview(reviewerCtx, request)
	if err != nil || next.CurrentPublishedProfileRevisionId.GetStringValue() != third.ProfileRevision.ProfileRevisionId {
		t.Fatalf("replacement %v %v", next, err)
	}
	// Both real protocols expose the same finalized history while projections remain local.
	var projection bson.M
	if err := database.Collection("application_profiles").FindOne(ctx, bson.M{"applicationId": appID}).Decode(&projection); err != nil {
		t.Fatal(err)
	}
	if projection["workingProfileRevisionId"] != nil || projection["currentPublishedProfileRevisionId"] != third.ProfileRevision.ProfileRevisionId {
		t.Fatal(projection)
	}
	if count, err := database.Collection("application_publications").CountDocuments(ctx, bson.M{"applicationId": appID}); err != nil || count != 0 {
		t.Fatalf("publication side effect %d %v", count, err)
	}
	if resolver.calls.Load() != 0 {
		t.Fatal("unexpected external inspection")
	}

	t.Run("BR-PRF-057 profile review workspace", func(t *testing.T) {
		pending := makeSubmission(appID, "Profile_Decision Café")
		auditorToken := e2eSignReviewerIdentity(t, key, "profile-auditor", "app.profile.review.history.read")
		otherToken := e2eSignReviewerIdentity(t, key, "other-profile-reviewer", "app.profile.review")
		workspace := queryv1.NewApplicationProfileReviewWorkspaceServiceClient(connection)
		auditor := metadata.NewOutgoingContext(ctx, metadata.Pairs(transport.IdentityHeader, auditorToken))
		other := metadata.NewOutgoingContext(ctx, metadata.Pairs(transport.IdentityHeader, otherToken))
		list := func(c context.Context, input *queryv1.ListApplicationProfileReviewWorkspaceQuery) (*queryv1.ApplicationProfileReviewWorkspacePage, error) {
			t.Helper()
			return workspace.ListApplicationProfileReviewWorkspace(c, &queryv1.ListApplicationProfileReviewWorkspaceRequest{Query: input})
		}
		for _, tc := range []struct {
			name string
			want queryv1.ProfileReviewWorkspaceNameMatch
		}{
			{"Decision", queryv1.ProfileReviewWorkspaceNameMatch_SUBMITTED_DISPLAY_NAME},
			{"DECISION", queryv1.ProfileReviewWorkspaceNameMatch_APPLICATION_TECHNICAL_NAME},
			{"Cafe\u0301", queryv1.ProfileReviewWorkspaceNameMatch_SUBMITTED_DISPLAY_NAME},
		} {
			page, err := list(reviewerCtx, &queryv1.ListApplicationProfileReviewWorkspaceQuery{
				Source: queryv1.ProfileReviewWorkspaceSource_PENDING, Selector: &queryv1.ListApplicationProfileReviewWorkspaceQuery_NameContains{NameContains: tc.name},
			})
			if err != nil || len(page.GetItems()) != 1 || page.Items[0].GetProfileReviewId() != pending.Review.ProfileReviewId ||
				page.Items[0].GetNameMatch() != tc.want || page.Items[0].GetPending() == nil {
				t.Fatalf("pending match %q got %v, %v", tc.name, page, err)
			}
		}
		filter := &queryv1.ListApplicationProfileReviewWorkspaceQuery{
			Source: queryv1.ProfileReviewWorkspaceSource_ALL, PageSize: 1,
			Selector: &queryv1.ListApplicationProfileReviewWorkspaceQuery_ApplicationId{ApplicationId: appID},
		}
		if count := actorDirectory.calls.Load(); count != 0 {
			t.Fatalf("pending and legacy reads made %d actor directory calls", count)
		}
		page, err := list(auditor, filter)
		if err != nil || len(page.GetItems()) != 1 || page.Items[0].GetDecided().GetDecidedBy() != "profile-reviewer" ||
			page.Items[0].GetDecided().GetDecidedByDeveloperHandle() != "reviewer-dev" || page.GetNextPageToken() == "" || actorDirectory.calls.Load() != 1 {
			t.Fatalf("ALL first page %v, %v", page, err)
		}
		filter.PageToken = page.GetNextPageToken()
		start := page.Items[0].GetProfileReviewId()
		page, err = list(auditor, filter)
		if err != nil || len(page.GetItems()) != 1 || page.Items[0].GetProfileReviewId() == start {
			t.Fatalf("ALL continuation %v, %v", page, err)
		}
		filter.Source = queryv1.ProfileReviewWorkspaceSource_MINE
		if _, err = list(reviewerCtx, filter); status.Code(err) != codes.InvalidArgument {
			t.Fatal("cursor crossed scope and actor", err)
		}
		filter.PageToken = ""
		if _, err = list(auditor, filter); status.Code(err) != codes.PermissionDenied {
			t.Fatal("history-only acquired MINE", err)
		}
		if page, err = list(other, filter); err != nil || len(page.GetItems()) != 0 {
			t.Fatal("MINE leaked another reviewer's decision", page, err)
		}
		filter.Source = queryv1.ProfileReviewWorkspaceSource_PENDING
		if _, err = list(auditor, filter); status.Code(err) != codes.PermissionDenied {
			t.Fatal("history-only acquired PENDING", err)
		}
		if _, err = reviewClient.DecideApplicationProfileRevisionReview(auditor, request); status.Code(err) != codes.PermissionDenied {
			t.Fatal("history-only acquired a decision command", err)
		}
		history := &queryv1.GetApplicationProfileReviewHistoryRequest{
			ApplicationId: appID, ProfileRevisionId: second.ProfileRevision.ProfileRevisionId, ProfileReviewId: second.Review.ProfileReviewId,
			Source: queryv1.ProfileReviewWorkspaceSource_ALL,
		}
		generatedWorkspace := queryv1.NewApplicationProfileReviewWorkspaceServiceHTTPClient(httpClient)
		auditorHeaders := http.Header{transport.IdentityHeader: []string{auditorToken}}
		historyDetail, err := generatedWorkspace.GetApplicationProfileReviewHistory(ctx, history, khttp.Header(&auditorHeaders))
		if err != nil || !proto.Equal(historyDetail.GetReview(), rejected.Review) || historyDetail.GetReviewPolicy().GetVersion() != "app-profile-review-v1" ||
			historyDetail.GetDecidedByDeveloperHandle() != "reviewer-dev" || auditorHeaders.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("original history detail %v, %v", historyDetail, err)
		}
		actorDirectory.unavailable.Store(true)
		fallback, err := workspace.GetApplicationProfileReviewHistory(auditor, history)
		if err != nil || fallback.DecidedByDeveloperHandle != nil || !proto.Equal(fallback.GetReview(), rejected.Review) {
			t.Fatalf("directory error changed history: %v, %v", fallback, err)
		}
		fallbackJSON, err := protojson.Marshal(fallback)
		if err != nil || bytes.Contains(fallbackJSON, []byte("decidedByDeveloperHandle")) {
			t.Fatal("fallback should omit the optional handle")
		}
		history.Source = queryv1.ProfileReviewWorkspaceSource_MINE
		if _, err = workspace.GetApplicationProfileReviewHistory(other, history); status.Code(err) != codes.NotFound {
			t.Fatal("MINE detail leaked another reviewer's decision", err)
		}
		known := &queryv1.GetApplicationProfileReviewRequest{ApplicationId: appID, ProfileRevisionId: history.ProfileRevisionId, ProfileReviewId: history.ProfileReviewId}
		if _, err = queryClient.GetApplicationProfileReview(auditor, known); status.Code(err) != codes.PermissionDenied {
			t.Fatal("history-only acquired original reviewer detail", err)
		}
		knownDetail, err := queryClient.GetApplicationProfileReview(other, known)
		if err != nil || knownDetail.GetCurrentPublishedProfile().GetPublished().GetDisplayName() != "Next" ||
			!proto.Equal(knownDetail.GetReview(), rejected.Review) {
			t.Fatalf("original reviewer detail changed %v, %v", knownDetail, err)
		}
		for _, tc := range []struct {
			token string
			body  string
			code  int
		}{
			{"", `{"source":"PENDING"}`, 401},
			{auditorToken, `{"source":"PENDING","nameContains":"invalid?"}`, 403},
			{reviewerToken, `{"source":"PENDING","source":"PENDING"}`, 400},
			{reviewerToken, `{"source":"PENDING","unknown":true}`, 400},
			{reviewerToken, `{"source":"PENDING","nameContains":"Decision","applicationId":"invalid"}`, 400},
			{reviewerToken, `{"source":"PENDING","nameContains":"Decision"}`, 200},
		} {
			code, responseHeaders, raw := e2eHTTPAdminTransfer(t, httpAddress, tc.token, http.MethodPost, "/v1/reviews/application-profiles/workspace:search", []byte(tc.body))
			if code != tc.code || responseHeaders.Get("Cache-Control") != "private, no-store" {
				t.Fatalf("workspace HTTP got %d, want %d, %s", code, tc.code, raw)
			}
		}
	})
}

type profileReviewActorE2EServer struct {
	actorv1.UnimplementedProfileReviewActorHandleDirectoryServer
	calls       atomic.Int32
	unavailable atomic.Bool
}

func startProfileReviewActorE2EServer(t *testing.T, directory *profileReviewActorE2EServer) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	actorv1.RegisterProfileReviewActorHandleDirectoryServer(server, directory)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String()
}

func (s *profileReviewActorE2EServer) BatchGetProfileReviewActorHandles(ctx context.Context, request *actorv1.BatchGetProfileReviewActorHandlesRequest) (*actorv1.BatchGetProfileReviewActorHandlesResponse, error) {
	s.calls.Add(1)
	auth := metadata.ValueFromIncomingContext(ctx, "authorization")
	if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") {
		return nil, status.Error(codes.Unauthenticated, "missing service identity")
	}
	if s.unavailable.Load() {
		return nil, status.Error(codes.Unavailable, "directory unavailable")
	}
	response := &actorv1.BatchGetProfileReviewActorHandlesResponse{}
	for _, id := range request.GetAuthIds() {
		entry := &actorv1.ProfileReviewActorHandle{AuthId: id}
		if id == "profile-reviewer" {
			entry.DeveloperHandle = proto.String("reviewer-dev")
		}
		response.Entries = append(response.Entries, entry)
	}
	return response, nil
}
