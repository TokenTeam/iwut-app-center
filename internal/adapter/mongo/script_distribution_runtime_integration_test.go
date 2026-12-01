package mongo

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	cd "iwut-app-center/internal/catalog/domain"
	cp "iwut-app-center/internal/catalog/port"
	od "iwut-app-center/internal/oauthclient/domain"
	op "iwut-app-center/internal/oauthclient/port"
	pd "iwut-app-center/internal/publication/domain"
	rd "iwut-app-center/internal/review/domain"
	sd "iwut-app-center/internal/script/domain"
	sp "iwut-app-center/internal/script/port"
	"iwut-app-center/internal/shared"
	vd "iwut-app-center/internal/version/domain"
)

func TestScriptDistributionRuntimeIntegration_UCAPP047_BRSCR019020(t *testing.T) {
	db := migratedIntegrationDatabase(t, integrationClient(t))
	base, app, version, at := publishedAppScriptFixture(t, db, "script-runtime", true)
	stable := addScriptPublicationVersion(t, db, base, nil, "unconditional-stable", nil)
	publications := NewApplicationPublicationRepository(db)
	stableCandidate, err := publications.LoadStablePlacementCandidate(t.Context(), app.applicationID, 1, pd.ApplicationVersionID(stable.versionID), app.adminID, nil)
	if err != nil {
		t.Fatal(err)
	}
	publicationID := pd.ApplicationPublicationID(nextIntegrationApplicationReviewID(t))
	if _, err := publications.SetStable(t.Context(), stableCandidate, &publicationID, pd.ApplicationPublicationHistoryID(nextIntegrationApplicationReviewID(t)), app.adminID, publicationTestValidation(), time.Now()); err != nil {
		t.Fatal(err)
	}
	revision := int64(1)
	placePublication(t, publications, loadPublicationCandidate(t, publications, app, 1, &revision), app)
	link := createIntegrationTesterJoinLink(t, NewApplicationTesterJoinLinkRepository(db), app.applicationID, app.adminID, nil, newIntegrationTesterJoinLink(t, app.applicationID, app.adminID)).JoinLink()
	member := joinIntegrationTesterMembership(t, NewApplicationTesterMembershipRepository(db), link, newIntegrationTesterMembership(t, link, "script-runtime-tester")).Membership()
	caller := member.TesterAuthID()
	host := []cd.CapabilityName{"camera.read.v1"}
	test, unified, catalog := NewTestLaunchResolver(db), NewUnifiedLaunchResolver(db), NewPublicCatalogRepository(db)
	writer := NewScriptPublicationRepository(db)
	checkReady := func() {
		t.Helper()
		if target, err := test.ResolveForTester(t.Context(), app.applicationID, caller, 1, host); err != nil || target.VersionID() != app.versionID.String() {
			t.Fatal("test target", err)
		}
		if target, err := unified.Resolve(t.Context(), app.applicationID, caller, 1, host); err != nil || target.Channel() != cd.LaunchChannelTest {
			t.Fatal("unified target", err)
		}
		if item, err := catalog.GetPublic(t.Context(), app.applicationID, caller, 1, host); err != nil || item.LaunchTarget().VersionID() != app.versionID.String() {
			t.Fatal("catalog target", err)
		}
		if item, err := myTestRepository(db).GetMyTest(t.Context(), app.applicationID, caller, 1, host); err != nil || item.Item.Availability != cd.MyTestReady {
			t.Fatal("my test ready", err)
		}
	}
	checkReady()
	if _, err := writer.ApplyPublication(t.Context(), scriptPublicationCommand(t, version.ResourceID, "", sd.ClearScriptHead, 2, at)); err != nil {
		t.Fatal(err)
	}
	checkReady()
	if _, err := writer.ApplyPublication(t.Context(), scriptPublicationCommand(t, version.ResourceID, "", sd.SuspendScript, 1, at)); err != nil {
		t.Fatal(err)
	}
	if _, err := test.ResolveForTester(t.Context(), app.applicationID, caller, 1, host); !errors.Is(err, cp.ErrApplicationTestTargetUnavailable) {
		t.Fatal("suspended pure Test", err)
	}
	if _, err := unified.Resolve(t.Context(), app.applicationID, caller, 1, host); !errors.Is(err, cp.ErrApplicationLaunchTargetUnavailable) {
		t.Fatal("suspended Test downgraded to Stable", err)
	}
	if target, err := unified.Resolve(t.Context(), app.applicationID, caller, 1, nil); err != nil || target.VersionID() != stable.versionID.String() {
		t.Fatal("capability branch no longer allowed Stable", err)
	}
	if target, err := unified.Resolve(t.Context(), app.applicationID, "ordinary-user", 1, nil); err != nil || target.VersionID() != stable.versionID.String() {
		t.Fatal("private Test altered ordinary runtime", err)
	}
	if _, err := catalog.GetPublic(t.Context(), app.applicationID, caller, 1, host); !errors.Is(err, cp.ErrPublicApplicationNotFound) {
		t.Fatal("catalog downgraded blocked target", err)
	}
	if page, err := catalog.ListPublic(t.Context(), caller, 1, host, 20, ""); err != nil || len(page.Items()) != 0 {
		t.Fatal("catalog did not hide blocked target", err)
	}
	if item, err := catalog.GetPublic(t.Context(), app.applicationID, "ordinary-user", 1, nil); err != nil || item.LaunchTarget().VersionID() != stable.versionID.String() {
		t.Fatal("ordinary catalog changed", err)
	}
	card, err := myTestRepository(db).GetMyTest(t.Context(), app.applicationID, caller, 1, host)
	if err != nil || card.Item.Availability != cd.MyTestScriptDependencyUnavailable || card.Item.LaunchTarget != nil || len(card.Item.MissingCapabilities) != 0 {
		t.Fatal("script-unavailable card", err)
	}
	card, err = myTestRepository(db).GetMyTest(t.Context(), app.applicationID, caller, 1, nil)
	if err != nil || card.Item.Availability != cd.MyTestCapabilitiesInsufficient {
		t.Fatal("capability priority", err)
	}
	if _, err := test.ResolveForTester(t.Context(), app.applicationID, "ordinary-user", 1, host); !errors.Is(err, cp.ErrApplicationTesterRequired) {
		t.Fatal("script result leaked before membership", err)
	}

	if _, err := writer.ApplyPublication(t.Context(), scriptPublicationCommand(t, version.ResourceID, "", sd.RestoreScript, 2, at)); err != nil {
		t.Fatal(err)
	}
	checkReady()
	// A valid Test cannot bypass the ordinary catalog's independent Stable gate.
	revision = 2
	stableCandidate, err = publications.LoadStablePlacementCandidate(t.Context(), app.applicationID, 1, pd.ApplicationVersionID(app.versionID), app.adminID, &revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := publications.SetStable(t.Context(), stableCandidate, nil, pd.ApplicationPublicationHistoryID(nextIntegrationApplicationReviewID(t)), app.adminID, publicationTestValidation(), time.Now()); err != nil {
		t.Fatal(err)
	}
	revision = 3
	placePublication(t, publications, loadPublicationCandidate(t, publications, stable, 1, &revision), stable)
	if _, err := writer.ApplyPublication(t.Context(), scriptPublicationCommand(t, version.ResourceID, "", sd.SuspendScript, 3, at)); err != nil {
		t.Fatal(err)
	}
	if target, err := unified.Resolve(t.Context(), app.applicationID, caller, 1, nil); err != nil || target.VersionID() != stable.versionID.String() {
		t.Fatal("independent Test qualification", err)
	}
	if _, err := catalog.GetPublic(t.Context(), app.applicationID, caller, 1, nil); !errors.Is(err, cp.ErrPublicApplicationNotFound) {
		t.Fatal("Test bypassed unavailable Stable baseline", err)
	}
	if card, err := myTestRepository(db).GetMyTest(t.Context(), app.applicationID, caller, 1, nil); err != nil || card.Item.Availability != cd.MyTestReady {
		t.Fatal("my test incorrectly required Stable", err)
	}

	if _, err := writer.ApplyPublication(t.Context(), scriptPublicationCommand(t, version.ResourceID, "", sd.RestoreScript, 4, at)); err != nil {
		t.Fatal(err)
	}
	revision = 4
	placePublication(t, publications, loadPublicationCandidate(t, publications, app, 1, &revision), app)
	if _, err := db.Collection(scriptPublishedVersionsCollection).DeleteOne(t.Context(), bson.M{"resourceId": version.ResourceID, "version.versionId": version.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := unified.Resolve(t.Context(), app.applicationID, caller, 1, host); !errors.Is(err, cp.ErrApplicationRuntimeStateInconsistent) {
		t.Fatal("missing proof became normal unavailable", err)
	}
	if _, err := test.ResolveForTester(t.Context(), app.applicationID, caller, 1, host); !errors.Is(err, cp.ErrApplicationTestPublicationInconsistent) {
		t.Fatal("pure Test proof damage", err)
	}
	if _, err := catalog.ListPublic(t.Context(), caller, 1, host, 20, ""); !errors.Is(err, cp.ErrApplicationCatalogStateInconsistent) {
		t.Fatal("catalog hid corrupted proof", err)
	}
	if _, err := myTestRepository(db).GetMyTest(t.Context(), app.applicationID, caller, 1, host); !errors.Is(err, cd.ErrMyTestApplicationStateInconsistent) {
		t.Fatal("corruption became an unavailable card", err)
	}
}

func TestScriptDistributionOAuthIntegration_UCAPP047_BRSCR020(t *testing.T) {
	t.Run("required", func(t *testing.T) { testScriptRuntimeAvailability(t, false) })
	t.Run("optional", func(t *testing.T) { testScriptRuntimeAvailability(t, true) })
}

func testScriptRuntimeAvailability(t *testing.T, optional bool) {
	f := newOAuthProviderFixture(t)
	version, _, at := approvedPublicationFixture(t, f.db)
	if _, err := NewScriptPublicationRepository(f.db).ApplyPublication(t.Context(), scriptPublicationCommand(t, version.ResourceID, version.ID, sd.PublishScript, 1, at)); err != nil {
		t.Fatal(err)
	}
	refs := []shared.ScriptReference{{ResourceID: string(version.ResourceID), VersionID: string(version.ID)}}
	writer := NewApplicationVersionRepository(f.db)
	draft, err := writer.CreateDraft(t.Context(), f.seed.adminID, integrationApplicationVersionDraft(t, f.seed.applicationID, f.seed.adminID.String(), "oauth-script").WithScriptReferences(refs))
	if err != nil {
		t.Fatal(err)
	}
	label, _ := vd.NewVersionLabel("oauth-script")
	launch, _ := vd.NewLaunchURL("https://example.edu/apps/oauth-script")
	rpc, _ := vd.NewRPCApiRange(1, 3)
	caps, _ := vd.NewCapabilitySet([]string{"camera.read.v1"})
	scopeName := "script." + string(version.ResourceID)
	required, optionalNames := []string{"profile.basic", scopeName}, []string(nil)
	if optional {
		required, optionalNames = []string{"profile.basic"}, []string{scopeName}
	}
	scopes, _ := vd.NewScopeRequest(required, optionalNames)
	redirects, _ := vd.NewOAuthRedirectConfiguration([]string{"https://public-one.oauth.example.edu/callback"}, []string{"https://confidential-one.oauth.example.edu/callback"})
	replacement, err := vd.NewDraftApplicationVersionReplacementWithOAuth(label, launch, rpc, caps, scopes, redirects)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.ReplaceDraft(t.Context(), f.seed.applicationID, draft.ID(), f.seed.adminID, 1, replacement.WithScriptReferences(refs), time.Now()); err != nil {
		t.Fatal(err)
	}
	seed := f.seed
	seed.versionID = rd.ApplicationVersionID(draft.ID())
	seed.reviewID = nextIntegrationApplicationReviewID(t)
	submitter := NewApplicationReviewRepository(f.db)
	candidate := loadReviewCandidate(t, submitter, seed.applicationID, seed.versionID, seed.adminID.String(), 2)
	if _, err := submitter.Submit(t.Context(), candidate, seed.reviewID, seed.adminID, 41, "public-https.v1", time.Now()); err != nil {
		t.Fatal(err)
	}
	syncRepo := NewScriptScopeSourceRepository(f.db)
	for {
		now := time.Now().Add(time.Minute).UTC()
		lease, claimErr := syncRepo.ClaimScopeSource(t.Context(), now)
		if claimErr != nil {
			t.Fatal(claimErr)
		}
		if lease == nil {
			break
		}
		if completeErr := syncRepo.CompleteScopeSource(t.Context(), *lease, sp.ScopeSourceReceipt{
			OperationID: lease.Operation.ID, AggregateKey: lease.Operation.Target.AggregateKey(),
			RequestedSourceRevision: lease.Operation.Target.SourceRevision, RequestedTargetDigest: strings.Repeat("a", 64),
			Outcome: sp.ScopeSourceApplied, SourceRevision: lease.Operation.Target.SourceRevision, TargetDigest: strings.Repeat("a", 64),
		}, now); completeErr != nil {
			t.Fatal(completeErr)
		}
	}
	approvePublicationVersion(t, f.db, seed)
	revision := int64(1)
	publications := NewApplicationPublicationRepository(f.db)
	placePublication(t, publications, loadPublicationCandidate(t, publications, seed, 1, &revision), seed)
	provider := NewOAuthProviderRepository(f.db, providerTestSecretVerifier{})
	runtime, err := provider.ResolveRuntime(t.Context(), f.publicID, od.ChannelTest, 1, 2, time.Now())
	if err != nil || runtime.VersionID != seed.versionID.String() {
		t.Fatal("script-bound OAuth runtime", err)
	}
	if len(runtime.ScriptBindings) != 1 || runtime.ScriptBindings[0].ScopeName != scopeName ||
		runtime.ScriptBindings[0].VersionID != string(version.ID) || runtime.ScriptBindings[0].Digest != version.Content.Digest ||
		runtime.ScriptBindings[0].SourceRevision != 2 {
		t.Fatalf("invalid exact content binding: %+v", runtime.ScriptBindings)
	}
	binding := runtime.ScriptBindings[0]
	execution := NewScriptDistributionRepository(f.db, ScriptQueryCursorKey{})
	proof := sp.ScriptExecutionAuthorization{
		Target: sd.ApplicationScriptTarget{ApplicationID: seed.applicationID, ApplicationVersionID: runtime.VersionID,
			PublicationRevision: runtime.PublicationRevision, Channel: string(runtime.Channel), RPCAPIMajor: runtime.RPCAPIMajor},
		Subject: f.membership.TesterAuthID(), ClientID: f.publicID.String(), ClientEpoch: runtime.AuthorizationEpoch,
		ProfileRevisionID: runtime.Display.ProfileRevisionID,
		Descriptor: sd.ScriptDescriptor{ResourceID: version.ResourceID, VersionID: version.ID, Format: binding.Format,
			Digest: binding.Digest, ByteLength: binding.ByteLength},
		SourceRevision: binding.SourceRevision, SourceDigest: binding.TargetDigest,
	}
	if body, err := execution.GetScriptExecutionContent(t.Context(), proof, time.Now()); err != nil || body.Content.Text != version.Content.Text {
		t.Fatal("protected execution failed to return the original bytes", err)
	}
	mutations := []func(*sp.ScriptExecutionAuthorization){
		func(p *sp.ScriptExecutionAuthorization) { p.Subject = "non-tester" },
		func(p *sp.ScriptExecutionAuthorization) { p.ClientEpoch++ },
		func(p *sp.ScriptExecutionAuthorization) { p.Target.PublicationRevision++ },
		func(p *sp.ScriptExecutionAuthorization) { p.Descriptor.Digest = strings.Repeat("b", 64) },
		func(p *sp.ScriptExecutionAuthorization) { p.SourceRevision++ },
	}
	for i, mutate := range mutations {
		mismatch := proof
		mutate(&mismatch)
		if body, err := execution.GetScriptExecutionContent(t.Context(), mismatch, time.Now()); !errors.Is(err, sd.ErrScriptContentUnavailable) || body.Content.Text != "" {
			t.Fatalf("mismatch %d exposed protected bytes: %v", i, err)
		}
	}
	wrong := runtime.Version()
	wrong.ScriptBindingsDigest = strings.Repeat("b", 64)
	if _, err := provider.ResolveAuthorizationContext(t.Context(), f.publicID, f.membership.TesterAuthID(), od.ChannelTest, 1, 2, wrong, time.Now()); !errors.Is(err, op.ErrRuntimeVersionChanged) {
		t.Fatal("authorization accepted an unrelated binding digest", err)
	}
	before, err := provider.GetPublishedRedirects(t.Context(), seed.applicationID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewScriptPublicationRepository(f.db).ApplyPublication(t.Context(), scriptPublicationCommand(t, version.ResourceID, "", sd.SuspendScript, 1, at)); err != nil {
		t.Fatal(err)
	}
	afterPause, err := provider.ResolveRuntime(t.Context(), f.publicID, od.ChannelTest, 1, 2, time.Now())
	oldRuntimeErr := op.ErrRuntimeUnavailable
	if optional {
		oldRuntimeErr = op.ErrRuntimeVersionChanged
		if err != nil || !slices.Equal(afterPause.OptionalScopes, []string{scopeName}) ||
			len(afterPause.ScriptBindings) != 1 || !afterPause.ScriptBindings[0].Unavailable ||
			afterPause.ScriptBindings[0].VersionID != string(version.ID) || afterPause.ScriptBindings[0].SourceRevision != 0 {
			t.Fatalf("optional pause lost approved declaration or application runtime: %v", err)
		}
		if _, err := provider.ResolveAuthorizationContext(t.Context(), f.publicID, f.membership.TesterAuthID(), od.ChannelTest, 1, 2, afterPause.Version(), time.Now()); err != nil {
			t.Fatal("optional pause blocked current authorization context", err)
		}
	} else if !errors.Is(err, op.ErrRuntimeUnavailable) {
		t.Fatal("pre-login bypassed script pause", err)
	}
	if _, err := provider.ResolveAuthorizationContext(t.Context(), f.publicID, f.membership.TesterAuthID(), od.ChannelTest, 1, 2, runtime.Version(), time.Now()); !errors.Is(err, oldRuntimeErr) {
		t.Fatal("unchanged tuple bypassed current gate", err)
	}
	if body, err := execution.GetScriptExecutionContent(t.Context(), proof, time.Now()); !errors.Is(err, sd.ErrScriptContentUnavailable) || body.Content.Text != "" {
		t.Fatal("paused resource still returned protected content", err)
	}
	after, err := provider.GetPublishedRedirects(t.Context(), seed.applicationID, time.Now())
	if err != nil || before.ApplicationID != after.ApplicationID || !slices.Equal(before.Entries, after.Entries) || !slices.Equal(before.RedirectURIs, after.RedirectURIs) {
		t.Fatal("script pause altered sector callback facts", err)
	}
	if _, err := f.db.Collection(scriptPublishedVersionsCollection).DeleteOne(t.Context(), bson.M{"resourceId": version.ResourceID, "version.versionId": version.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.ResolveRuntime(t.Context(), f.publicID, od.ChannelTest, 1, 2, time.Now()); !errors.Is(err, op.ErrStateInconsistent) {
		t.Fatal("missing permanent proof was treated as normal optional unavailability", err)
	}

}
