//go:build wireinject
// +build wireinject

package main

import (
	"github.com/go-kratos/kratos/v2"
	"github.com/goforj/wire"
	profileport "iwut-app-center/internal/profile/port"

	"iwut-app-center/internal/adapter/auth"
	"iwut-app-center/internal/adapter/generator"
	"iwut-app-center/internal/adapter/mongo"
	"iwut-app-center/internal/adapter/oauthcredential"
	"iwut-app-center/internal/adapter/preflight"
	"iwut-app-center/internal/adapter/testercredential"
	"iwut-app-center/internal/adapter/transport"
	"iwut-app-center/internal/application/usecase"
	catalogusecase "iwut-app-center/internal/catalog/usecase"
	"iwut-app-center/internal/config"
	filterusecase "iwut-app-center/internal/filter/usecase"
	managementusecase "iwut-app-center/internal/management/usecase"
	oauthclientusecase "iwut-app-center/internal/oauthclient/usecase"
	profileusecase "iwut-app-center/internal/profile/usecase"
	publicationusecase "iwut-app-center/internal/publication/usecase"
	reviewusecase "iwut-app-center/internal/review/usecase"
	scriptport "iwut-app-center/internal/script/port"
	scriptusecase "iwut-app-center/internal/script/usecase"
	testerusecase "iwut-app-center/internal/tester/usecase"
	versionusecase "iwut-app-center/internal/version/usecase"
)

// wireApp is the composition root injector. Generate wire_gen.go with:
//
//	wire gen ./cmd/app-center
//
// Do not hand-edit the generated file.
func wireAppWithResolver(configuration config.Config, resolver preflight.Resolver) (*kratos.App, func(), error) {
	panic(wire.Build(
		generator.ProviderSet,
		generator.NewScriptResourceUUIDv7Generator,
		generator.NewScriptVersionUUIDv7Generator,
		generator.NewScriptReviewUUIDv7Generator,
		generator.NewScriptPublicationUUIDv7Generator,
		wire.Bind(new(scriptport.PublicationEventIDGenerator), new(*generator.ScriptPublicationUUIDv7Generator)),
		mongo.NewScriptPublicationRepository,
		wire.Bind(new(scriptport.PublicationRepository), new(*mongo.ScriptPublicationRepository)),
		scriptusecase.NewPublicationHandler,
		wire.Bind(new(scriptport.ResourceIDGenerator), new(*generator.ScriptResourceUUIDv7Generator)),
		wire.Bind(new(scriptport.VersionIDGenerator), new(*generator.ScriptVersionUUIDv7Generator)),
		wire.Bind(new(scriptport.ReviewIDGenerator), new(*generator.ScriptReviewUUIDv7Generator)),
		wire.Bind(new(scriptport.Clock), new(*generator.SystemClock)),
		mongo.NewScriptResourceRepository,
		mongo.NewScriptVersionRepository,
		mongo.NewScriptDistributionRepository,
		wire.Bind(new(scriptport.ScriptDistributionRepository), new(*mongo.ScriptDistributionRepository)),
		scriptusecase.NewScriptDistribution,
		transport.NewScriptDistributionService,
		mongo.NewScriptQueryRepository,
		provideScriptQueryCursorKey,
		wire.Bind(new(scriptport.ScriptQueryRepository), new(*mongo.ScriptQueryRepository)),
		scriptusecase.NewScriptQuery,
		transport.NewScriptQueryService,
		wire.Bind(new(scriptport.ResourceRepository), new(*mongo.ScriptResourceRepository)),
		wire.Bind(new(scriptport.DraftRepository), new(*mongo.ScriptVersionRepository)),
		wire.Bind(new(scriptport.ReviewSubmissionRepository), new(*mongo.ScriptVersionRepository)),
		scriptusecase.NewResourceHandlers,
		scriptusecase.NewDraftHandlers,
		scriptusecase.NewSubmitDraftHandler,
		scriptusecase.NewDecideReviewHandler,
		mongo.NewScriptCascadeRepository,
		wire.Bind(new(scriptport.ReviewDecisionRepository), new(*mongo.ScriptVersionRepository)),
		wire.Bind(new(scriptport.CascadeRepository), new(*mongo.ScriptCascadeRepository)),
		wire.Bind(new(scriptport.SystemPrincipalResolver), new(*auth.GRPCSystemPrincipalResolver)),
		scriptusecase.NewCascadeHandler,
		provideScriptCascadeWorker,
		mongo.NewScriptScopeSourceRepository,
		provideScriptScopeSourceRunner,
		provideApplicationVersionManagementCursorKey,
		provideTesterManagementCursorKey,
		provideMyTestApplicationCursorKey,
		provideProfileManagementCursorKey,
		catalogusecase.NewMyTestApplications,
		wire.Bind(new(transport.MyTestApplicationsHandler), new(*catalogusecase.MyTestApplications)),
		testerusecase.NewManagementQuery,
		wire.Bind(new(transport.TesterManagementQueryHandler), new(*testerusecase.ManagementQuery)),
		managementusecase.NewQuery,
		wire.Bind(new(transport.ApplicationManagementQueryHandler), new(*managementusecase.Query)),
		usecase.NewApplicationAdminTransferHandlers,
		provideIncomingTransferCursorKey,
		providePlatformApplicationCursorKey,
		provideManagementActivityCursorKey,
		usecase.NewManagementActivityQueries,
		wire.Bind(new(transport.ManagementActivityQueryHandler), new(*usecase.ManagementActivityQueries)),
		usecase.NewPlatformApplicationQueries,
		wire.Bind(new(transport.PlatformApplicationQueryHandler), new(*usecase.PlatformApplicationQueries)),
		usecase.NewIncomingApplicationAdminTransfers,
		wire.Bind(new(transport.IncomingApplicationAdminTransfersHandler), new(*usecase.IncomingApplicationAdminTransfers)),
		usecase.NewApplicationClosureHandlers,
		usecase.NewApplicationOperationsHandlers,
		wire.Bind(new(transport.ApplicationOperationsHandlers), new(*usecase.ApplicationOperationsHandlers)),
		usecase.NewApplicationArchivalHandlers,
		wire.Bind(new(transport.ApplicationArchivalHandlers), new(*usecase.ApplicationArchivalHandlers)),
		wire.Bind(new(transport.ApplicationClosureHandlers), new(*usecase.ApplicationClosureHandlers)),
		wire.Bind(new(transport.ApplicationAdminTransferHandlers), new(*usecase.ApplicationAdminTransferHandlers)),
		filterusecase.NewHandlers,
		wire.Bind(new(transport.ApplicationFilterHandlers), new(*filterusecase.Handlers)),
		oauthcredential.ProviderSet,
		oauthclientusecase.NewHandlers,
		wire.Bind(new(transport.OAuthClientHandlers), new(*oauthclientusecase.Handlers)),
		oauthclientusecase.NewProviderHandlers,
		wire.Bind(new(transport.OAuthClientProviderHandlers), new(*oauthclientusecase.ProviderHandlers)),
		profileusecase.NewCreateApplicationProfileRevisionHandler,
		profileusecase.NewProfileReviewQuery,
		provideProfileReviewDecisionActorDirectory,
		profileusecase.NewManagementQuery,
		wire.Bind(new(transport.ApplicationProfileManagementQueryHandler), new(*profileusecase.ManagementQuery)),
		wire.Bind(new(profileport.ManagementResponseSizer), new(*transport.ProfileManagementResponseSizer)),
		wire.Bind(new(transport.ApplicationProfileReviewQueryHandler), new(*profileusecase.ProfileReviewQuery)),
		profileusecase.NewDecideApplicationProfileRevisionReviewHandler,
		wire.Bind(new(transport.DecideApplicationProfileRevisionReviewHandler), new(*profileusecase.DecideApplicationProfileRevisionReviewHandler)),
		profileusecase.NewSubmitApplicationProfileRevisionReviewHandler,
		wire.Bind(new(transport.SubmitApplicationProfileRevisionReviewHandler), new(*profileusecase.SubmitApplicationProfileRevisionReviewHandler)),
		profileusecase.NewUpdateDraftApplicationProfileRevisionHandler,
		wire.Bind(new(transport.UpdateDraftApplicationProfileRevisionHandler), new(*profileusecase.UpdateDraftApplicationProfileRevisionHandler)),
		wire.Bind(new(transport.CreateApplicationProfileRevisionHandler), new(*profileusecase.CreateApplicationProfileRevisionHandler)),
		catalogusecase.NewResolveTestLaunchTarget,
		wire.Bind(new(transport.ResolveTestLaunchTargetHandler), new(*catalogusecase.ResolveTestLaunchTarget)),
		catalogusecase.NewResolveLaunchTarget,
		wire.Bind(new(transport.ResolveLaunchTargetHandler), new(*catalogusecase.ResolveLaunchTarget)),
		catalogusecase.NewPublicCatalog,
		wire.Bind(new(transport.PublicCatalogHandler), new(*catalogusecase.PublicCatalog)),
		testercredential.ProviderSet,
		provideTesterJoinURLPrefix,
		testerusecase.NewCreateOrRotateTesterJoinLinkHandler,
		testerusecase.NewJoinApplicationAsTesterHandler,
		testerusecase.NewRemoveApplicationTesterHandler,
		testerusecase.NewLeaveApplicationAsTesterHandler,
		wire.Bind(new(transport.LeaveApplicationAsTesterHandler), new(*testerusecase.LeaveApplicationAsTesterHandler)),
		testerusecase.NewRevokeTesterJoinLinkHandler,
		wire.Bind(new(transport.RevokeTesterJoinLinkHandler), new(*testerusecase.RevokeTesterJoinLinkHandler)),
		wire.Bind(new(transport.RemoveApplicationTesterHandler), new(*testerusecase.RemoveApplicationTesterHandler)),
		wire.Bind(new(transport.JoinApplicationAsTesterHandler), new(*testerusecase.JoinApplicationAsTesterHandler)),
		wire.Bind(new(transport.CreateOrRotateTesterJoinLinkHandler), new(*testerusecase.CreateOrRotateTesterJoinLinkHandler)),
		auth.ProviderSet,
		mongo.ProviderSet,
		preflight.ProviderSet,
		transport.ProviderSet,
		usecase.NewCreateApplicationHandler,
		versionusecase.NewCreateApplicationVersionHandler,
		versionusecase.NewUpdateDraftApplicationVersionHandler,
		versionusecase.NewAbandonApplicationVersionDraftHandler,
		versionusecase.NewManagementQuery,
		reviewusecase.NewSubmitApplicationVersionReviewHandler,
		reviewusecase.NewReviewQuery,
		wire.Bind(new(transport.ApplicationReviewQueryHandler), new(*reviewusecase.ReviewQuery)),
		publicationusecase.NewPlaceApprovedVersionInTestSlotHandler,
		wire.Bind(new(transport.PlaceApprovedVersionInTestSlotHandler), new(*publicationusecase.PlaceApprovedVersionInTestSlotHandler)),
		publicationusecase.NewSetApprovedVersionInStableSlotHandler,
		wire.Bind(new(transport.SetApprovedVersionInStableSlotHandler), new(*publicationusecase.SetApprovedVersionInStableSlotHandler)),
		publicationusecase.NewClearStableSlotHandler,
		wire.Bind(new(transport.ClearStableSlotHandler), new(*publicationusecase.ClearStableSlotHandler)),
		publicationusecase.NewClearTestSlotHandler,
		wire.Bind(new(transport.ClearTestSlotHandler), new(*publicationusecase.ClearTestSlotHandler)),
		publicationusecase.NewSetGreyRolloutHandler,
		wire.Bind(new(transport.SetGreyRolloutHandler), new(*publicationusecase.SetGreyRolloutHandler)),
		publicationusecase.NewClearGreyRolloutHandler,
		wire.Bind(new(transport.ClearGreyRolloutHandler), new(*publicationusecase.ClearGreyRolloutHandler)),
		reviewusecase.NewDecideApplicationVersionReviewHandler,
		reviewusecase.NewRestoreRejectedApplicationVersionHandler,
		wire.Bind(new(transport.CreateApplicationHandler), new(*usecase.CreateApplicationHandler)),
		wire.Bind(new(transport.CreateApplicationVersionHandler), new(*versionusecase.CreateApplicationVersionHandler)),
		wire.Bind(new(transport.UpdateDraftApplicationVersionHandler), new(*versionusecase.UpdateDraftApplicationVersionHandler)),
		wire.Bind(new(transport.AbandonApplicationVersionDraftHandler), new(*versionusecase.AbandonApplicationVersionDraftHandler)),
		wire.Bind(new(transport.ApplicationVersionManagementQueryHandler), new(*versionusecase.ManagementQuery)),
		wire.Bind(new(transport.SubmitApplicationVersionReviewHandler), new(*reviewusecase.SubmitApplicationVersionReviewHandler)),
		wire.Bind(new(transport.DecideApplicationVersionReviewHandler), new(*reviewusecase.DecideApplicationVersionReviewHandler)),
		wire.Bind(new(transport.RestoreRejectedApplicationVersionHandler), new(*reviewusecase.RestoreRejectedApplicationVersionHandler)),
		provideMongoClient,
		provideMongoDatabaseWithReadiness,
		provideReadinessState,
		provideObservability,
		provideInitialApplicationQuota,
		provideServiceIdentitySigner,
		provideAuthScopeCatalogConnectionWithObservability,
		provideIdentityConfig,
		provideServiceIdentityConfig,
		provideServiceIdentityVerifier,
		provideServerConfigWithObservability,
		provideAppWithOwnerExit,
		provideOwnerExitHandlers,
		provideOwnerExitWorker,
		provideApplicationClosureWorker,
	))
}
