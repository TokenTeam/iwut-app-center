package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	activitypb "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_management_activity"
	testcatalogv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/test_application_catalog"
	"io"
	catalogdomain "iwut-app-center/internal/catalog/domain"
	profiledomain "iwut-app-center/internal/profile/domain"
	publicationdomain "iwut-app-center/internal/publication/domain"
	"net/http"
	"strings"
	"time"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/middleware"
	kgrpc "github.com/go-kratos/kratos/v2/transport/grpc"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"google.golang.org/grpc/codes"

	testerdomain "iwut-app-center/internal/tester/domain"

	applicationv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application"
	applicationadmintransferv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_admin_transfer"
	applicationarchivalv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_archival"
	applicationcatalogv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_catalog"
	applicationclosurev1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_closure"
	filterv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_filter"
	applicationmanagementv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_management"
	applicationoperationsv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_operations"
	platformqueryv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_platform_query"
	profilereviewv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_profile_review"
	applicationprofilereviewqueryv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_profile_review_query"
	profilev1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_profile_revision"
	publicationv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_publication"
	applicationreviewv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_review"
	applicationreviewqueryv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_review_query"
	applicationversionv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_version"
	catalogv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/catalog"
	oauthclientv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/oauth_client"
	runtimev1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/runtime_resolution"
	scriptauthoringv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_authoring"
	scriptdistributionv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_distribution"
	scriptpublicationv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_publication"
	scriptqueryv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_query"
	scriptreviewv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_review"
	testerjoinlinkv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/tester_join_link"
	testermanagementv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/tester_management"
	testermembershipv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/tester_membership"
)

const (
	DecideApplicationProfileReviewInternalPath   = "/v1/applications/{application_id}/profile-revisions/{profile_revision_id}/reviews/{profile_review_id}/decision"
	DecideApplicationProfileReviewExternalPath   = ServicePrefix + DecideApplicationProfileReviewInternalPath
	DecideApplicationProfileReviewGRPCMethod     = profilereviewv1.OperationApplicationProfileReviewDecideApplicationProfileRevisionReview
	SubmitApplicationProfileReviewInternalPath   = "/v1/applications/{application_id}/profile-revisions/{profile_revision_id}/reviews"
	SubmitApplicationProfileReviewExternalPath   = ServicePrefix + SubmitApplicationProfileReviewInternalPath
	SubmitApplicationProfileReviewGRPCMethod     = profilereviewv1.OperationApplicationProfileReviewSubmitApplicationProfileRevisionReview
	UpdateApplicationProfileRevisionInternalPath = "/v1/applications/{application_id}/profile-revisions/{profile_revision_id}"
	UpdateApplicationProfileRevisionExternalPath = ServicePrefix + UpdateApplicationProfileRevisionInternalPath
	UpdateApplicationProfileRevisionGRPCMethod   = profilev1.OperationApplicationProfileRevisionUpdateApplicationProfileRevision
	CreateApplicationProfileRevisionInternalPath = "/v1/applications/{application_id}/profile-revisions"
	CreateApplicationProfileRevisionExternalPath = ServicePrefix + CreateApplicationProfileRevisionInternalPath
	CreateApplicationProfileRevisionGRPCMethod   = profilev1.OperationApplicationProfileRevisionCreateApplicationProfileRevision

	ResolveTestLaunchTargetInternalPath = "/v1/applications/{application_id}/test-launch:resolve"
	ResolveTestLaunchTargetExternalPath = ServicePrefix + ResolveTestLaunchTargetInternalPath
	ResolveTestLaunchTargetGRPCMethod   = catalogv1.OperationCatalogResolveTestLaunchTarget
	ResolveLaunchTargetInternalPath     = "/v1/applications/{application_id}/launch-target:resolve"
	ResolveLaunchTargetExternalPath     = ServicePrefix + ResolveLaunchTargetInternalPath
	ResolveLaunchTargetGRPCMethod       = runtimev1.OperationRuntimeResolutionServiceResolveLaunchTarget
	ListPublicApplicationsInternalPath  = "/v1/catalog/applications:search"
	ListPublicApplicationsExternalPath  = ServicePrefix + ListPublicApplicationsInternalPath
	ListPublicApplicationsGRPCMethod    = applicationcatalogv1.OperationApplicationCatalogServiceListPublicApplications
	GetPublicApplicationInternalPath    = "/v1/catalog/applications/{application_id}:get"
	GetPublicApplicationExternalPath    = ServicePrefix + GetPublicApplicationInternalPath
	GetPublicApplicationGRPCMethod      = applicationcatalogv1.OperationApplicationCatalogServiceGetPublicApplication

	RevokeTesterJoinLinkInternalPath           = "/v1/applications/{application_id}/tester-join-links/{join_link_id}"
	RevokeTesterJoinLinkExternalPath           = ServicePrefix + RevokeTesterJoinLinkInternalPath
	RevokeTesterJoinLinkGRPCMethod             = testerjoinlinkv1.OperationTesterJoinLinkRevokeTesterJoinLink
	LeaveApplicationAsTesterInternalPath       = "/v1/applications/{application_id}/tester-memberships/{membership_id}:leave"
	LeaveApplicationAsTesterExternalPath       = ServicePrefix + LeaveApplicationAsTesterInternalPath
	LeaveApplicationAsTesterGRPCMethod         = testermembershipv1.OperationTesterMembershipLeaveApplicationAsTester
	RemoveApplicationTesterInternalPath        = "/v1/applications/{application_id}/tester-memberships/{membership_id}"
	RemoveApplicationTesterExternalPath        = ServicePrefix + RemoveApplicationTesterInternalPath
	RemoveApplicationTesterGRPCMethod          = testermembershipv1.OperationTesterMembershipRemoveApplicationTester
	JoinApplicationAsTesterInternalPath        = "/v1/tester-join-links/{join_link_id}/memberships"
	JoinApplicationAsTesterExternalPath        = ServicePrefix + JoinApplicationAsTesterInternalPath
	JoinApplicationAsTesterGRPCMethod          = testermembershipv1.OperationTesterMembershipJoinApplicationAsTester
	CreateOrRotateTesterJoinLinkInternalPath   = "/v1/applications/{application_id}/tester-join-links"
	CreateOrRotateTesterJoinLinkExternalPath   = ServicePrefix + CreateOrRotateTesterJoinLinkInternalPath
	CreateOrRotateTesterJoinLinkGRPCMethod     = testerjoinlinkv1.OperationTesterJoinLinkCreateOrRotateTesterJoinLink
	PlaceApprovedVersionInTestSlotInternalPath = "/v1/applications/{application_id}/publications/{rpc_api_major}/test-slot"
	PlaceApprovedVersionInTestSlotExternalPath = ServicePrefix + PlaceApprovedVersionInTestSlotInternalPath
	PlaceApprovedVersionInTestSlotGRPCMethod   = publicationv1.OperationApplicationPublicationPlaceApprovedVersionInTestSlot
	SetApprovedVersionInStableSlotInternalPath = "/v1/applications/{application_id}/publications/{rpc_api_major}/stable-slot"
	SetApprovedVersionInStableSlotExternalPath = ServicePrefix + SetApprovedVersionInStableSlotInternalPath
	SetApprovedVersionInStableSlotGRPCMethod   = publicationv1.OperationApplicationPublicationSetApprovedVersionInStableSlot
	ClearStableSlotInternalPath                = SetApprovedVersionInStableSlotInternalPath
	ClearStableSlotExternalPath                = SetApprovedVersionInStableSlotExternalPath
	ClearStableSlotGRPCMethod                  = publicationv1.OperationApplicationPublicationClearStableSlot
	ClearTestSlotInternalPath                  = PlaceApprovedVersionInTestSlotInternalPath
	ClearTestSlotExternalPath                  = PlaceApprovedVersionInTestSlotExternalPath
	ClearTestSlotGRPCMethod                    = publicationv1.OperationApplicationPublicationClearTestSlot
	SetGreyRolloutInternalPath                 = "/v1/applications/{application_id}/publications/{rpc_api_major}/grey-rollout"
	SetGreyRolloutExternalPath                 = ServicePrefix + SetGreyRolloutInternalPath
	SetGreyRolloutGRPCMethod                   = publicationv1.OperationApplicationPublicationSetGreyRollout
	ClearGreyRolloutInternalPath               = SetGreyRolloutInternalPath
	ClearGreyRolloutExternalPath               = SetGreyRolloutExternalPath
	ClearGreyRolloutGRPCMethod                 = publicationv1.OperationApplicationPublicationClearGreyRollout
	// ServicePrefix is the Gateway-only service prefix. It is not part of the
	// Proto HTTP annotation.
	ServicePrefix = "/app-center"
	// CreateApplicationInternalPath is the HTTP path declared by the Proto
	// google.api.http annotation.
	CreateApplicationInternalPath = "/v1/applications"
	// CreateApplicationExternalPath is the client-visible path after the Gateway
	// strips ServicePrefix.
	CreateApplicationExternalPath = ServicePrefix + CreateApplicationInternalPath
	// CreateApplicationGRPCMethod is the generated full method name.
	CreateApplicationGRPCMethod = applicationv1.OperationApplicationCreateApplication
	// CreateApplicationVersionInternalPath is declared by the UC-APP-002 Proto.
	CreateApplicationVersionInternalPath       = "/v1/applications/{application_id}/versions"
	CreateApplicationVersionExternalPath       = ServicePrefix + CreateApplicationVersionInternalPath
	CreateApplicationVersionGRPCMethod         = applicationversionv1.OperationApplicationVersionCreateApplicationVersion
	UpdateApplicationVersionInternalPath       = "/v1/applications/{application_id}/versions/{version_id}"
	UpdateApplicationVersionExternalPath       = ServicePrefix + UpdateApplicationVersionInternalPath
	UpdateApplicationVersionGRPCMethod         = applicationversionv1.OperationApplicationVersionUpdateApplicationVersion
	AbandonApplicationVersionInternalPath      = "/v1/applications/{application_id}/versions/{version_id}"
	AbandonApplicationVersionExternalPath      = ServicePrefix + AbandonApplicationVersionInternalPath
	AbandonApplicationVersionGRPCMethod        = applicationversionv1.OperationApplicationVersionAbandonApplicationVersionDraft
	ListApplicationVersionsInternalPath        = "/v1/applications/{application_id}/versions:search"
	ListApplicationVersionsExternalPath        = ServicePrefix + ListApplicationVersionsInternalPath
	ListApplicationVersionsGRPCMethod          = applicationversionv1.OperationApplicationVersionListApplicationVersions
	GetApplicationVersionInternalPath          = "/v1/applications/{application_id}/versions/{version_id}"
	GetApplicationVersionExternalPath          = ServicePrefix + GetApplicationVersionInternalPath
	GetApplicationVersionGRPCMethod            = applicationversionv1.OperationApplicationVersionGetApplicationVersion
	SubmitApplicationVersionReviewInternalPath = "/v1/applications/{application_id}/versions/{version_id}/reviews"
	SubmitApplicationVersionReviewExternalPath = ServicePrefix + SubmitApplicationVersionReviewInternalPath
	SubmitApplicationVersionReviewGRPCMethod   = applicationreviewv1.OperationApplicationReviewSubmitApplicationVersionReview
	RestoreApplicationVersionInternalPath      = "/v1/applications/{application_id}/versions/{version_id}/reviews/{review_id}/draft-restoration"
	RestoreApplicationVersionExternalPath      = ServicePrefix + RestoreApplicationVersionInternalPath
	RestoreApplicationVersionGRPCMethod        = applicationreviewv1.OperationApplicationReviewRestoreRejectedApplicationVersionToDraft
	DecideApplicationVersionReviewInternalPath = "/v1/applications/{application_id}/versions/{version_id}/reviews/{review_id}/decision"
	DecideApplicationVersionReviewExternalPath = ServicePrefix + DecideApplicationVersionReviewInternalPath
	DecideApplicationVersionReviewGRPCMethod   = applicationreviewv1.OperationApplicationReviewDecideApplicationVersionReview

	RegisterOAuthClientInternalPath              = "/v1/applications/{application_id}/oauth-registrations/{channel}/clients"
	RegisterOAuthClientExternalPath              = ServicePrefix + RegisterOAuthClientInternalPath
	RegisterOAuthClientGRPCMethod                = oauthclientv1.OperationOAuthClientServiceRegisterOAuthClient
	GetApplicationOAuthRegistrationInternalPath  = "/v1/applications/{application_id}/oauth-registrations/{channel}"
	GetApplicationOAuthRegistrationExternalPath  = ServicePrefix + GetApplicationOAuthRegistrationInternalPath
	GetApplicationOAuthRegistrationGRPCMethod    = oauthclientv1.OperationOAuthClientServiceGetApplicationOAuthRegistration
	SetOAuthClientStatusInternalPath             = "/v1/oauth-clients/{client_id}/status"
	SetOAuthClientStatusExternalPath             = ServicePrefix + SetOAuthClientStatusInternalPath
	SetOAuthClientStatusGRPCMethod               = oauthclientv1.OperationOAuthClientServiceSetOAuthClientStatus
	GetOAuthClientCredentialMetadataInternalPath = "/v1/oauth-clients/{client_id}/credential"
	GetOAuthClientCredentialMetadataExternalPath = ServicePrefix + GetOAuthClientCredentialMetadataInternalPath
	GetOAuthClientCredentialMetadataGRPCMethod   = oauthclientv1.OperationOAuthClientServiceGetOAuthClientCredentialMetadata
	RotateOAuthClientSecretInternalPath          = "/v1/oauth-clients/{client_id}/credential-rotations"
	RotateOAuthClientSecretExternalPath          = ServicePrefix + RotateOAuthClientSecretInternalPath
	RotateOAuthClientSecretGRPCMethod            = oauthclientv1.OperationOAuthClientServiceRotateOAuthClientSecret

	ApplicationFilterInternalPath    = "/v1/applications/{application_id}/filter"
	ApplicationFilterExternalPath    = ServicePrefix + ApplicationFilterInternalPath
	GetApplicationFilterGRPCMethod   = filterv1.OperationApplicationFilterServiceGetApplicationFilter
	SetApplicationFilterGRPCMethod   = filterv1.OperationApplicationFilterServiceSetApplicationFilter
	ClearApplicationFilterGRPCMethod = filterv1.OperationApplicationFilterServiceClearApplicationFilter
)

// ServerConfig carries the two listen addresses validated at startup.
type ServerConfig struct {
	ScriptExecutionProof         ScriptExecutionProofConfig
	HTTPAddr                     string
	GRPCAddr                     string
	ApplicationClosureEnabled    bool
	ApplicationOperationsEnabled bool
	ObservabilityMiddleware      middleware.Middleware
	HTTPNotFoundHandler          http.Handler
	HTTPMethodNotAllowedHandler  http.Handler
	ReadinessCheck               func(context.Context) error
	ReadinessTimeout             time.Duration
	RegisterObservableOperations func(kind string, operations []string)
}

// Servers groups the two Kratos transports that share one ApplicationService.
type Servers struct {
	HTTP *khttp.Server
	GRPC *kgrpc.Server
}

func NewServersWithOAuthProvider(
	config ServerConfig,
	verifier *IdentityVerifier,
	service *ApplicationService,
	versionService *ApplicationVersionService,
	reviewService *ApplicationReviewService,
	publicationService *ApplicationPublicationService,
	testerJoinLinkService *TesterJoinLinkService,
	testerMembershipService *TesterMembershipService,
	catalogService *CatalogService,
	profileService *ApplicationProfileRevisionService,
	profileReviewService *ApplicationProfileReviewService,
	oauthClientService *OAuthClientService,
	filterService *ApplicationFilterService,
	serviceVerifier *ServiceIdentityVerifier,
	oauthProviderService *OAuthClientProviderService,
) (*Servers, error) {
	return NewServers(config, verifier, service, versionService, reviewService, publicationService, testerJoinLinkService, testerMembershipService, catalogService, profileService, profileReviewService, oauthClientService, filterService, serviceVerifier, oauthProviderService)
}

func NewServersWithRuntimeResolutionAndOAuthProvider(
	config ServerConfig,
	verifier *IdentityVerifier,
	service *ApplicationService,
	versionService *ApplicationVersionService,
	reviewService *ApplicationReviewService,
	publicationService *ApplicationPublicationService,
	testerJoinLinkService *TesterJoinLinkService,
	testerMembershipService *TesterMembershipService,
	catalogService *CatalogService,
	runtimeResolutionService *RuntimeResolutionService,
	profileService *ApplicationProfileRevisionService,
	profileReviewService *ApplicationProfileReviewService,
	oauthClientService *OAuthClientService,
	filterService *ApplicationFilterService,
	serviceVerifier *ServiceIdentityVerifier,
	oauthProviderService *OAuthClientProviderService,
) (*Servers, error) {
	return NewServers(config, verifier, service, versionService, reviewService, publicationService, testerJoinLinkService, testerMembershipService, catalogService, profileService, profileReviewService, oauthClientService, runtimeResolutionService, filterService, serviceVerifier, oauthProviderService)
}

func NewServersWithApplicationCatalogAndOAuthProvider(config ServerConfig, verifier *IdentityVerifier, service *ApplicationService, versionService *ApplicationVersionService, reviewService *ApplicationReviewService, reviewQueryService *ApplicationReviewQueryService, publicationService *ApplicationPublicationService, testerJoinLinkService *TesterJoinLinkService, testerMembershipService *TesterMembershipService, catalogService *CatalogService, runtimeResolutionService *RuntimeResolutionService, applicationCatalogService *ApplicationCatalogService, managementService *ApplicationManagementQueryService, profileService *ApplicationProfileRevisionService, profileReviewService *ApplicationProfileReviewService, profileReviewQueryService *ApplicationProfileReviewQueryService, oauthClientService *OAuthClientService, filterService *ApplicationFilterService, transferService *ApplicationAdminTransferService, closureService *ApplicationClosureService, operationsService *ApplicationOperationsService, archivalService *ApplicationArchivalService, testerManagementService *ApplicationTesterManagementService, testCatalogService *TestApplicationCatalogService, scripts *ScriptManagementService, scriptQueries *ScriptQueryService, scriptDistribution *ScriptDistributionService, platformQueries *ApplicationPlatformQueryService, activityQueries *ApplicationManagementActivityService, serviceVerifier *ServiceIdentityVerifier, oauthProviderService *OAuthClientProviderService) (*Servers, error) {
	return NewServers(config, verifier, service, versionService, reviewService, publicationService, testerJoinLinkService, testerMembershipService, catalogService, profileService, profileReviewService, oauthClientService, reviewQueryService, profileReviewQueryService, runtimeResolutionService, applicationCatalogService, managementService, filterService, transferService, closureService, operationsService, archivalService, testerManagementService, testCatalogService, scripts, scriptQueries, scriptDistribution, platformQueries, activityQueries, serviceVerifier, oauthProviderService)
}

func NewServers(
	config ServerConfig,
	verifier *IdentityVerifier,
	service *ApplicationService,
	versionService *ApplicationVersionService,
	reviewService *ApplicationReviewService,
	publicationService *ApplicationPublicationService,
	testerJoinLinkService *TesterJoinLinkService,
	testerMembershipService *TesterMembershipService,
	catalogService *CatalogService,
	profileService *ApplicationProfileRevisionService,
	profileReviewService *ApplicationProfileReviewService,
	oauthClientService *OAuthClientService,
	providerRuntime ...any,
) (*Servers, error) {
	if verifier == nil {
		return nil, errors.New("transport servers: identity verifier is required")
	}
	if service == nil {
		return nil, errors.New("transport servers: application service is required")
	}
	if versionService == nil {
		return nil, errors.New("transport servers: application version service is required")
	}
	if reviewService == nil {
		return nil, errors.New("transport servers: application review service is required")
	}

	if publicationService == nil {
		return nil, errors.New("transport servers: application publication service is required")
	}
	if testerJoinLinkService == nil {
		return nil, errors.New("transport servers: tester join link service is required")
	}
	if testerMembershipService == nil {
		return nil, errors.New("transport servers: tester membership service is required")
	}
	if catalogService == nil {
		return nil, errors.New("transport servers: catalog service is required")
	}
	if profileService == nil {
		return nil, errors.New("transport servers: application profile revision service is required")
	}
	if profileReviewService == nil {
		return nil, errors.New("transport servers: application profile review service is required")
	}
	if oauthClientService == nil {
		return nil, errors.New("transport servers: OAuth client service is required")
	}
	var serviceVerifier *ServiceIdentityVerifier
	var oauthProviderService *OAuthClientProviderService
	var filterService *ApplicationFilterService
	var runtimeResolutionService *RuntimeResolutionService
	var applicationCatalogService *ApplicationCatalogService
	var managementService *ApplicationManagementQueryService
	var reviewQueryService *ApplicationReviewQueryService
	var profileReviewQueryService *ApplicationProfileReviewQueryService
	var transferService *ApplicationAdminTransferService
	var closureService *ApplicationClosureService
	var operationsService *ApplicationOperationsService
	var archivalService *ApplicationArchivalService
	var testerManagementService *ApplicationTesterManagementService
	var testCatalogService *TestApplicationCatalogService
	var scripts *ScriptManagementService
	var scriptQueries *ScriptQueryService
	var scriptDistribution *ScriptDistributionService
	var platformQueries *ApplicationPlatformQueryService
	var activityQueries *ApplicationManagementActivityService
	for _, runtime := range providerRuntime {
		switch value := runtime.(type) {
		case *ApplicationManagementActivityService:
			if value == nil || activityQueries != nil {
				return nil, errors.New("transport servers: management activity service is invalid")
			}
			activityQueries = value
		case *ApplicationPlatformQueryService:
			if value == nil || platformQueries != nil {
				return nil, errors.New("transport servers: platform application query service is invalid")
			}
			platformQueries = value
		case *ScriptDistributionService:
			if value == nil || scriptDistribution != nil {
				return nil, errors.New("transport servers: script distribution service is invalid")
			}
			scriptDistribution = value
		case *ScriptQueryService:
			if value == nil || scriptQueries != nil {
				return nil, errors.New("transport servers: script query service is invalid")
			}
			scriptQueries = value
		case *ScriptManagementService:
			if value == nil || scripts != nil {
				return nil, errors.New("transport servers: script management service is invalid")
			}
			scripts = value
		case *TestApplicationCatalogService:
			if value == nil || testCatalogService != nil {
				return nil, errors.New("transport servers: test application catalog service is invalid")
			}
			testCatalogService = value
		case *ApplicationTesterManagementService:
			if value == nil || testerManagementService != nil {
				return nil, errors.New("transport servers: tester management service is invalid")
			}
			testerManagementService = value
		case *RuntimeResolutionService:
			if value == nil || runtimeResolutionService != nil {
				return nil, errors.New("transport servers: runtime resolution service is invalid")
			}
			runtimeResolutionService = value
		case *ApplicationCatalogService:
			if value == nil || applicationCatalogService != nil {
				return nil, errors.New("transport servers: application catalog service is invalid")
			}
			applicationCatalogService = value
		case *ApplicationManagementQueryService:
			if value == nil || managementService != nil {
				return nil, errors.New("transport servers: application management query service is invalid")
			}
			managementService = value
		case *ApplicationReviewQueryService:
			if value == nil || reviewQueryService != nil {
				return nil, errors.New("transport servers: application review query service is invalid")
			}
			reviewQueryService = value
		case *ApplicationProfileReviewQueryService:
			if value == nil || profileReviewQueryService != nil {
				return nil, errors.New("transport servers: application profile review query service is invalid")
			}
			profileReviewQueryService = value
		case *ApplicationFilterService:
			if value == nil || filterService != nil {
				return nil, errors.New("transport servers: application filter service is invalid")
			}
			filterService = value
		case *ApplicationAdminTransferService:
			if value == nil || transferService != nil {
				return nil, errors.New("transport servers: application administrator transfer service is invalid")
			}
			transferService = value
		case *ApplicationClosureService:
			if value == nil || closureService != nil {
				return nil, errors.New("transport servers: application closure service is invalid")
			}
			closureService = value
		case *ApplicationOperationsService:
			if value == nil || operationsService != nil {
				return nil, errors.New("transport servers: application operations service is invalid")
			}
			operationsService = value
		case *ApplicationArchivalService:
			if value == nil || archivalService != nil {
				return nil, errors.New("transport servers: application archival service is invalid")
			}
			archivalService = value
		case *ServiceIdentityVerifier:
			if value == nil || serviceVerifier != nil {
				return nil, errors.New("transport servers: service identity verifier is invalid")
			}
			serviceVerifier = value
		case *OAuthClientProviderService:
			if value == nil || oauthProviderService != nil {
				return nil, errors.New("transport servers: OAuth provider service is invalid")
			}
			oauthProviderService = value
		default:
			return nil, errors.New("transport servers: invalid optional runtime")
		}
	}
	serverMiddleware := []middleware.Middleware{}
	if config.ObservabilityMiddleware != nil {
		serverMiddleware = append(serverMiddleware, config.ObservabilityMiddleware)
	}
	serverMiddleware = append(serverMiddleware, identityMiddleware(verifier))
	notFoundHandler := config.HTTPNotFoundHandler
	if notFoundHandler == nil {
		notFoundHandler = http.NotFoundHandler()
	}
	methodNotAllowedHandler := config.HTTPMethodNotAllowedHandler
	if methodNotAllowedHandler == nil {
		methodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		})
	}
	filters := []khttp.FilterFunc{testerMembershipCredentialFilter(verifier)}
	var profileReviewWorkspace *ApplicationProfileReviewWorkspaceService
	if profileReviewQueryService != nil {
		profileReviewWorkspace = &ApplicationProfileReviewWorkspaceService{handler: profileReviewQueryService.handler}
		filters = append(filters, profileReviewWorkspaceHTTPFilter(verifier))
	}
	if activityQueries != nil {
		filters = append(filters, managementActivityHTTPFilter(verifier))
	}
	if platformQueries != nil {
		filters = append(filters, platformApplicationHTTPFilter(verifier))
	}
	if transferService != nil {
		filters = append(filters, incomingTransferHTTPFilter(verifier))
	}
	if scripts != nil {
		filters = append(filters, scriptManagementHTTPFilter(verifier))
	}
	if scriptQueries != nil {
		filters = append(filters, scriptQueryHTTPFilter(verifier))
	}
	if scriptDistribution != nil {
		filters = append(filters, scriptDistributionHTTPFilter(verifier))
	}
	httpServer := khttp.NewServer(
		khttp.Address(config.HTTPAddr),
		khttp.Filter(filters...),
		khttp.Middleware(serverMiddleware...),
		khttp.ResponseEncoder(createdResponseEncoder),
		khttp.ErrorEncoder(credentialSafeErrorEncoder),
		khttp.NotFoundHandler(notFoundHandler),
		khttp.MethodNotAllowedHandler(methodNotAllowedHandler),
	)
	registerHTTPHealth(httpServer, config.ReadinessCheck, config.ReadinessTimeout)
	if scriptDistribution != nil {
		scriptdistributionv1.RegisterScriptDistributionServiceHTTPServer(httpServer, scriptDistribution)
	}
	if scriptQueries != nil {
		scriptqueryv1.RegisterScriptQueryServiceHTTPServer(httpServer, scriptQueries)
	}
	if scripts != nil {
		scriptauthoringv1.RegisterScriptAuthoringServiceHTTPServer(httpServer, scripts)
		scriptreviewv1.RegisterScriptReviewServiceHTTPServer(httpServer, scripts)
		scriptpublicationv1.RegisterScriptPublicationServiceHTTPServer(httpServer, scripts)
	}
	profilereviewv1.RegisterApplicationProfileReviewHTTPServer(httpServer, profileReviewService)
	if profileReviewQueryService != nil {
		applicationprofilereviewqueryv1.RegisterApplicationProfileReviewQueryServiceHTTPServer(httpServer, profileReviewQueryService)
		applicationprofilereviewqueryv1.RegisterApplicationProfileReviewWorkspaceServiceHTTPServer(httpServer, profileReviewWorkspace)
	}
	profilev1.RegisterApplicationProfileRevisionHTTPServer(httpServer, profileService)
	catalogv1.RegisterCatalogHTTPServer(httpServer, catalogService)
	if testCatalogService != nil {
		testcatalogv1.RegisterTestApplicationCatalogServiceHTTPServer(httpServer, testCatalogService)
	}
	if runtimeResolutionService != nil {
		runtimev1.RegisterRuntimeResolutionServiceHTTPServer(httpServer, runtimeResolutionService)
	}
	if applicationCatalogService != nil {
		applicationcatalogv1.RegisterApplicationCatalogServiceHTTPServer(httpServer, applicationCatalogService)
	}
	if managementService != nil {
		applicationmanagementv1.RegisterApplicationManagementQueryServiceHTTPServer(httpServer, managementService)
	}
	if testerManagementService != nil {
		testermanagementv1.RegisterApplicationTesterManagementServiceHTTPServer(httpServer, testerManagementService)
	}
	testermembershipv1.RegisterTesterMembershipHTTPServer(httpServer, testerMembershipService)
	testerjoinlinkv1.RegisterTesterJoinLinkHTTPServer(httpServer, testerJoinLinkService)
	publicationv1.RegisterApplicationPublicationHTTPServer(httpServer, publicationService)
	applicationv1.RegisterApplicationHTTPServer(httpServer, service)
	if activityQueries != nil {
		activitypb.RegisterApplicationManagementActivityServiceHTTPServer(httpServer, activityQueries)
	}
	if platformQueries != nil {
		platformqueryv1.RegisterApplicationPlatformQueryServiceHTTPServer(httpServer, platformQueries)
	}
	applicationversionv1.RegisterApplicationVersionHTTPServer(httpServer, versionService)
	applicationreviewv1.RegisterApplicationReviewHTTPServer(httpServer, reviewService)
	if reviewQueryService != nil {
		applicationreviewqueryv1.RegisterApplicationReviewQueryServiceHTTPServer(httpServer, reviewQueryService)
	}
	oauthclientv1.RegisterOAuthClientServiceHTTPServer(httpServer, oauthClientService)
	if transferService != nil {
		applicationadmintransferv1.RegisterApplicationAdminTransferServiceHTTPServer(httpServer, transferService)
	}
	if closureService != nil && config.ApplicationClosureEnabled {
		applicationclosurev1.RegisterApplicationClosureServiceHTTPServer(httpServer, closureService)
	}
	if operationsService != nil && config.ApplicationOperationsEnabled {
		applicationoperationsv1.RegisterApplicationOperationsServiceHTTPServer(httpServer, operationsService)
	}
	if archivalService != nil {
		applicationarchivalv1.RegisterApplicationArchivalServiceHTTPServer(httpServer, archivalService)
	}
	if filterService != nil {
		filterv1.RegisterApplicationFilterServiceHTTPServer(httpServer, filterService)
	}
	scriptProofVerifier, err := loadScriptExecutionVerifier(config.ScriptExecutionProof, verifier, serviceVerifier)
	if err != nil {
		return nil, err
	}
	if scriptProofVerifier != nil && scriptDistribution == nil {
		return nil, errors.New("script execution requires script distribution")
	}
	grpcIdentityMiddleware := identityMiddleware(verifier)
	if serviceVerifier != nil {
		grpcIdentityMiddleware = authenticationMiddleware(verifier, serviceVerifier)
	}
	grpcMiddleware := []middleware.Middleware{}
	if config.ObservabilityMiddleware != nil {
		grpcMiddleware = append(grpcMiddleware, config.ObservabilityMiddleware)
	}
	grpcMiddleware = append(grpcMiddleware, grpcIdentityMiddleware)
	grpcServer := kgrpc.NewServer(kgrpc.Address(config.GRPCAddr), kgrpc.Middleware(grpcMiddleware...))
	if scriptProofVerifier != nil {
		scriptdistributionv1.RegisterScriptExecutionServiceServer(grpcServer, &scriptExecutionService{query: scriptDistribution.query, verifier: scriptProofVerifier})
	}
	profilereviewv1.RegisterApplicationProfileReviewServer(grpcServer, profileReviewService)
	if profileReviewQueryService != nil {
		applicationprofilereviewqueryv1.RegisterApplicationProfileReviewQueryServiceServer(grpcServer, profileReviewQueryService)
		applicationprofilereviewqueryv1.RegisterApplicationProfileReviewWorkspaceServiceServer(grpcServer, profileReviewWorkspace)
	}
	profilev1.RegisterApplicationProfileRevisionServer(grpcServer, profileService)
	catalogv1.RegisterCatalogServer(grpcServer, catalogService)
	if testCatalogService != nil {
		testcatalogv1.RegisterTestApplicationCatalogServiceServer(grpcServer, testCatalogService)
	}
	if runtimeResolutionService != nil {
		runtimev1.RegisterRuntimeResolutionServiceServer(grpcServer, runtimeResolutionService)
	}
	if applicationCatalogService != nil {
		applicationcatalogv1.RegisterApplicationCatalogServiceServer(grpcServer, applicationCatalogService)
	}
	if managementService != nil {
		applicationmanagementv1.RegisterApplicationManagementQueryServiceServer(grpcServer, managementService)
	}
	if testerManagementService != nil {
		testermanagementv1.RegisterApplicationTesterManagementServiceServer(grpcServer, testerManagementService)
	}
	testermembershipv1.RegisterTesterMembershipServer(grpcServer, testerMembershipService)
	testerjoinlinkv1.RegisterTesterJoinLinkServer(grpcServer, testerJoinLinkService)
	publicationv1.RegisterApplicationPublicationServer(grpcServer, publicationService)
	applicationv1.RegisterApplicationServer(grpcServer, service)
	if activityQueries != nil {
		activitypb.RegisterApplicationManagementActivityServiceServer(grpcServer, activityQueries)
	}
	if platformQueries != nil {
		platformqueryv1.RegisterApplicationPlatformQueryServiceServer(grpcServer, platformQueries)
	}
	applicationversionv1.RegisterApplicationVersionServer(grpcServer, versionService)
	applicationreviewv1.RegisterApplicationReviewServer(grpcServer, reviewService)
	if reviewQueryService != nil {
		applicationreviewqueryv1.RegisterApplicationReviewQueryServiceServer(grpcServer, reviewQueryService)
	}
	oauthclientv1.RegisterOAuthClientServiceServer(grpcServer, oauthClientService)
	if transferService != nil {
		applicationadmintransferv1.RegisterApplicationAdminTransferServiceServer(grpcServer, transferService)
	}
	if closureService != nil && config.ApplicationClosureEnabled {
		applicationclosurev1.RegisterApplicationClosureServiceServer(grpcServer, closureService)
	}
	if operationsService != nil && config.ApplicationOperationsEnabled {
		applicationoperationsv1.RegisterApplicationOperationsServiceServer(grpcServer, operationsService)
	}
	if archivalService != nil {
		applicationarchivalv1.RegisterApplicationArchivalServiceServer(grpcServer, archivalService)
	}
	if filterService != nil {
		filterv1.RegisterApplicationFilterServiceServer(grpcServer, filterService)
	}
	if oauthProviderService != nil {
		oauthclientv1.RegisterOAuthClientProviderServiceServer(grpcServer, oauthProviderService)
	}
	if scripts != nil {
		scriptauthoringv1.RegisterScriptAuthoringServiceServer(grpcServer, scripts)
		scriptreviewv1.RegisterScriptReviewServiceServer(grpcServer, scripts)
		scriptpublicationv1.RegisterScriptPublicationServiceServer(grpcServer, scripts)
	}
	if scriptQueries != nil {
		scriptqueryv1.RegisterScriptQueryServiceServer(grpcServer, scriptQueries)
	}
	if scriptDistribution != nil {
		scriptdistributionv1.RegisterScriptDistributionServiceServer(grpcServer, scriptDistribution)
	}
	registerObservableOperations(config.RegisterObservableOperations, httpServer, grpcServer)

	return &Servers{HTTP: httpServer, GRPC: grpcServer}, nil
}

// createdResponseEncoder turns the generated handler's default 200 into the
// contract's 201 Created without touching the shared gRPC service. Kratos
// stores the status in a response writer whose WriteHeader only records the
// code, so overriding it here is safe and transport-local.
func createdResponseEncoder(w http.ResponseWriter, r *http.Request, v any) error {
	switch response := v.(type) {
	case *testcatalogv1.MyTestApplicationPage, *testcatalogv1.MyTestApplicationDetail:
		w.Header().Set("Cache-Control", "private, no-store")
	case *profilereviewv1.DecideApplicationProfileRevisionReviewResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetProfileRevision().GetRevision()))
	case *profilereviewv1.SubmitApplicationProfileRevisionReviewResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetProfileRevision().GetRevision()))
		w.WriteHeader(http.StatusCreated)
	case *profilev1.UpdateApplicationProfileRevisionResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetRevision()))
	case *profilev1.CreateApplicationProfileRevisionResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetRevision()))
		w.WriteHeader(http.StatusCreated)
	case *catalogv1.TestLaunchDescriptor:
		w.Header().Set("Cache-Control", "private, no-store")
	case *runtimev1.LaunchTargetDescriptor:
		w.Header().Set("Cache-Control", "private, no-store")
	case *applicationcatalogv1.PublicApplicationCatalogPage, *applicationcatalogv1.PublicApplicationCatalogItem:
		w.Header().Set("Cache-Control", "private, no-store")
	case *platformqueryv1.PlatformApplicationPage, *platformqueryv1.PlatformApplicationSummary:
		w.Header().Set("Cache-Control", "private, no-store")
	case *applicationadmintransferv1.IncomingApplicationAdminTransferPage:
		w.Header().Set("Cache-Control", "private, no-store")
	case *applicationmanagementv1.OwnedApplicationPage, *applicationmanagementv1.OwnedApplicationManagementDetail:
		w.Header().Set("Cache-Control", "private, no-store")
	case *applicationreviewqueryv1.PendingApplicationVersionReviewPage, *applicationreviewqueryv1.ApplicationVersionReviewDetail:
		w.Header().Set("Cache-Control", "private, no-store")
	case *profilev1.OwnedApplicationProfileRevisionPage, *profilev1.OwnedApplicationProfileRevisionDetail:
		w.Header().Set("Cache-Control", "private, no-store")
	case *applicationprofilereviewqueryv1.PendingApplicationProfileReviewPage, *applicationprofilereviewqueryv1.ApplicationProfileReviewDetail:
		w.Header().Set("Cache-Control", "private, no-store")
	case *testerjoinlinkv1.RevokeTesterJoinLinkResponse:
		w.Header().Set("Cache-Control", "no-store")
	case *testermembershipv1.LeaveApplicationAsTesterResponse:
		w.Header().Set("Cache-Control", "private, no-store")
	case *testermembershipv1.RemoveApplicationTesterResponse:
		w.Header().Set("Cache-Control", "no-store")
	case *testermembershipv1.JoinApplicationAsTesterResponse:
		w.Header().Set("Cache-Control", "no-store")
		if response.GetJoined() {
			w.WriteHeader(http.StatusCreated)
		}
	case *testerjoinlinkv1.CreateOrRotateTesterJoinLinkResponse:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
	case *publicationv1.PlaceApprovedVersionInTestSlotResponse:
		if response.GetChanged() && response.GetPublication().GetRevision() == 1 {
			w.WriteHeader(http.StatusCreated)
		}
	case *publicationv1.SetApprovedVersionInStableSlotResponse:
		if response.GetChanged() && response.GetPublication().GetRevision() == 1 {
			w.WriteHeader(http.StatusCreated)
		}
	case *applicationv1.CreateApplicationResponse:
		w.WriteHeader(http.StatusCreated)
	case *applicationversionv1.CreateApplicationVersionResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetRevision()))
		w.WriteHeader(http.StatusCreated)
	case *applicationversionv1.UpdateApplicationVersionResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetRevision()))
	case *applicationversionv1.AbandonApplicationVersionDraftResponse:
		w.Header().Set("Cache-Control", "private, no-store")
	case *publicationv1.ClearTestSlotResponse:
		w.Header().Set("Cache-Control", "private, no-store")
	case *applicationversionv1.OwnedApplicationVersionPage, *applicationversionv1.OwnedApplicationVersionDetail:
		w.Header().Set("Cache-Control", "private, no-store")
	case *applicationreviewv1.SubmitApplicationVersionReviewResponse:
		if review := response.GetReview(); review != nil {
			w.Header().Set("Location", fmt.Sprintf(
				"/v1/applications/%s/versions/%s/reviews/%s",
				review.GetApplicationId(), review.GetVersionId(), review.GetReviewId(),
			))
		}
		w.WriteHeader(http.StatusCreated)
	case *oauthclientv1.RegisterOAuthClientResponse:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
	case *applicationadmintransferv1.InitiateApplicationAdminTransferResponse:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
	case *applicationadmintransferv1.GetApplicationOwnershipResponse,
		*applicationadmintransferv1.GetApplicationAdminTransferResponse,
		*applicationadmintransferv1.AcceptApplicationAdminTransferResponse,
		*applicationadmintransferv1.RejectApplicationAdminTransferResponse,
		*applicationadmintransferv1.CancelApplicationAdminTransferResponse:
		w.Header().Set("Cache-Control", "no-store")
	case *applicationclosurev1.CloseApplicationResponse:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusAccepted)
	case *applicationclosurev1.GetApplicationClosurePreviewResponse, *applicationclosurev1.GetApplicationClosureResponse:
		w.Header().Set("Cache-Control", "no-store")
	case *applicationoperationsv1.GetApplicationPlatformAvailabilityResponse, *applicationoperationsv1.SuspendApplicationResponse, *applicationoperationsv1.RestoreApplicationResponse:
		w.Header().Set("Cache-Control", "private, no-store")
	case *applicationarchivalv1.GetApplicationArchiveStateResponse, *applicationarchivalv1.ArchiveApplicationResponse, *applicationarchivalv1.UnarchiveApplicationResponse:
		w.Header().Set("Cache-Control", "private, no-store")
	case *oauthclientv1.GetApplicationOAuthRegistrationResponse,
		*oauthclientv1.SetOAuthClientStatusResponse,
		*oauthclientv1.GetOAuthClientCredentialMetadataResponse,
		*oauthclientv1.RotateOAuthClientSecretResponse:
		w.Header().Set("Cache-Control", "no-store")
	case *filterv1.GetApplicationFilterResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetFilter().GetRevision()))
	case *filterv1.SetApplicationFilterResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetFilter().GetRevision()))
		if response.GetChanged() && response.GetFilter().GetRevision() == 1 {
			w.WriteHeader(http.StatusCreated)
		}
	case *filterv1.ClearApplicationFilterResponse:
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", response.GetFilter().GetRevision()))
	}
	return khttp.DefaultResponseEncoder(w, r, v)
}

// HTTP binding failures occur before the service and can include raw JSON
// values. Never return those parser details on the credential-bearing route.
func credentialSafeErrorEncoder(w http.ResponseWriter, r *http.Request, err error) {
	if managementActivityHTTPOperation(r) != "" {
		managementActivityHTTPError(w, r, err)
		return
	}
	if platformApplicationHTTPOperation(r) != "" {
		platformApplicationHTTPError(w, r, err)
		return
	}
	if r.URL.Path == incomingTransferPath {
		incomingTransferHTTPError(w, r, err)
		return
	}
	if operation, _, _ := scriptDistributionHTTPRoute(r); operation != "" {
		scriptDistributionHTTPError(w, r, err)
		return
	}
	if operation, _, _ := scriptQueryHTTPRoute(r); operation != "" {
		scriptQueryHTTPError(w, r, err)
		return
	}
	if operation := scriptHTTPWriteOperation(r); operation != "" {
		scriptManagementHTTPError(w, r, operation, err)
		return
	}
	if isReviewDecisionHTTPRequest(r) || isApplicationManagementRequest(r) {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	if isMyTestApplicationRequest(r) {
		myTestApplicationSafeErrorEncoder(w, r, err)
		return
	}
	if isTesterManagementRequest(r) {
		w.Header().Set("Cache-Control", "private, no-store")
		if _, ok := testermanagementv1.ErrorReason_value[kerrors.FromError(err).Reason]; !ok {
			if kerrors.FromError(err).Code == http.StatusBadRequest {
				err = toTransportError(testerdomain.ErrInvalidApplicationTesterManagementQuery)
			} else {
				err = toTransportError(testerdomain.ErrInternal)
			}
		}
	}
	if isClearTestSlotRequest(r) {
		w.Header().Set("Cache-Control", "private, no-store")
		converted := kerrors.FromError(err)
		if _, ok := publicationv1.ErrorReason_value[converted.Reason]; !ok {
			if converted.Code == http.StatusBadRequest {
				err = transportStatus(codes.InvalidArgument, ReasonInvalidApplicationPublicationRevision, "publication revision is invalid")
			} else {
				err = transportStatus(codes.Internal, ReasonInternal, "internal failure")
			}
		}
	}
	if isApplicationVersionAbandonmentRequest(r) {
		w.Header().Set("Cache-Control", "private, no-store")
		converted := kerrors.FromError(err)
		if _, ok := applicationversionv1.ErrorReason_value[converted.Reason]; !ok {
			if converted.Code == http.StatusBadRequest {
				err = transportStatus(codes.InvalidArgument, ReasonInvalidApplicationVersionAbandonment, "application version abandonment is invalid")
			} else {
				err = transportStatus(codes.Internal, ReasonInternal, "internal failure")
			}
		}
	}
	if isApplicationVersionManagementRequest(r) {
		w.Header().Set("Cache-Control", "private, no-store")
		if _, ok := applicationversionv1.ErrorReason_value[kerrors.FromError(err).Reason]; !ok {
			if kerrors.FromError(err).Code == http.StatusBadRequest {
				err = transportStatus(codes.InvalidArgument, ReasonInvalidApplicationVersionQuery, "application version query is invalid")
			} else {
				err = transportStatus(codes.Internal, ReasonInternal, "internal failure")
			}
		}
	}
	if isApplicationArchivalRequest(r) {
		w.Header().Set("Cache-Control", "private, no-store")
		if _, ok := applicationarchivalv1.ErrorReason_value[kerrors.FromError(err).Reason]; !ok {
			if kerrors.FromError(err).Code == http.StatusBadRequest {
				err = transportStatus(codes.InvalidArgument, "ERROR_REASON_INVALID_APPLICATION_ARCHIVE_REQUEST", "application archive request is invalid")
			} else {
				err = transportStatus(codes.Internal, "ERROR_REASON_INTERNAL", "internal failure")
			}
		}
	}
	if isApplicationOperationsRequest(r) {
		w.Header().Set("Cache-Control", "private, no-store")
		if _, ok := applicationoperationsv1.ErrorReason_value[kerrors.FromError(err).Reason]; !ok {
			if kerrors.FromError(err).Code == http.StatusBadRequest {
				err = transportStatus(codes.InvalidArgument, "ERROR_REASON_INVALID_APPLICATION_OPERATION_REASON", "application operation request is invalid")
			} else {
				err = transportStatus(codes.Internal, "ERROR_REASON_INTERNAL", "internal failure")
			}
		}
	}
	if isApplicationClosureRequest(r) {
		applicationClosureSafeErrorEncoder(w, r, err)
		return
	}
	if isApplicationAdminTransferRequest(r) {
		applicationAdminTransferSafeErrorEncoder(w, r, err)
		return
	}
	if isApplicationFilterRequest(r) {
		applicationFilterSafeErrorEncoder(w, r, err)
		return
	}
	if isOAuthClientManagementRequest(r) {
		w.Header().Set("Cache-Control", "no-store")
	}
	if isDecideApplicationProfileReviewRequest(r) {
		profileDecisionErrorEncoder(w, r, err)
		return
	}
	if isSubmitApplicationProfileReviewRequest(r) {
		profileSubmissionErrorEncoder(w, r, err)
		return
	}
	if isCreateApplicationProfileRevisionRequest(r) || isUpdateApplicationProfileRevisionRequest(r) {
		profileSafeErrorEncoder(w, r, err)
		return
	}
	if isTestLaunchResolutionRequest(r) {
		catalogSafeErrorEncoder(w, r, err)
		return
	}
	if isRuntimeResolutionRequest(r) {
		runtimeResolutionSafeErrorEncoder(w, r, err)
		return
	}
	if isPublicCatalogRequest(r) {
		applicationCatalogSafeErrorEncoder(w, r, err)
		return
	}
	if isTesterJoinLinkRevocationRequest(r) {
		w.Header().Set("Cache-Control", "no-store")
		if _, ok := testerjoinlinkv1.ErrorReason_value[kerrors.FromError(err).Reason]; !ok {
			if kerrors.FromError(err).Code == http.StatusBadRequest {
				err = invalidRevokeTesterJoinLinkRequest()
			} else {
				err = toTransportError(testerdomain.NewInternalError(nil))
			}
		}
	}
	if isTesterExitRequest(r) {
		w.Header().Set("Cache-Control", "private, no-store")
		if _, ok := testermembershipv1.ErrorReason_value[kerrors.FromError(err).Reason]; !ok {
			if kerrors.FromError(err).Code == http.StatusBadRequest {
				err = toTransportError(testerdomain.ErrInvalidTesterExitRequest)
			} else {
				err = toTransportError(testerdomain.ErrApplicationTesterStateInconsistent)
			}
		}
	}
	if isTesterRemovalRequest(r) {
		w.Header().Set("Cache-Control", "no-store")
		if _, ok := testermembershipv1.ErrorReason_value[kerrors.FromError(err).Reason]; !ok {
			if kerrors.FromError(err).Code == http.StatusBadRequest {
				err = invalidRemoveTesterRequest()
			} else {
				err = toTransportError(testerdomain.NewInternalError(nil))
			}
		}
	}
	if isTesterMembershipRequest(r) {
		w.Header().Set("Cache-Control", "no-store")
		if _, ok := testermembershipv1.ErrorReason_value[kerrors.FromError(err).Reason]; !ok {
			if kerrors.FromError(err).Code == http.StatusBadRequest {
				err = toTransportError(testerdomain.ErrInvalidTesterJoinSecret)
			} else {
				err = toTransportError(testerdomain.NewInternalError(nil))
			}
		}
	}
	khttp.DefaultErrorEncoder(w, r, err)
}

func isApplicationManagementRequest(r *http.Request) bool {
	if r.Method == http.MethodPost && r.URL.Path == "/v1/applications:search" {
		return true
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "v1" && parts[1] == "applications" && parts[2] != ""
}

func isApplicationClosureRequest(r *http.Request) bool {
	path := strings.TrimPrefix(r.URL.Path, "/")
	parts := strings.Split(path, "/")
	if len(parts) == 4 && parts[0] == "v1" && parts[1] == "applications" && (parts[3] == "closure" || parts[3] == "closure-preview") {
		return r.Method == http.MethodGet
	}
	return len(parts) == 3 && parts[0] == "v1" && parts[1] == "applications" && strings.HasSuffix(parts[2], ":close") && r.Method == http.MethodPost
}

func isApplicationVersionManagementRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if r.Method == http.MethodPost && len(parts) == 4 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "versions:search" {
		return true
	}
	return r.Method == http.MethodGet && parts[0] == "v1" && len(parts) >= 4 && parts[1] == "applications" &&
		((len(parts) == 5 && parts[3] == "versions") || (len(parts) == 4 && parts[3] == "script-candidates"))
}

func isApplicationVersionAbandonmentRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return r.Method == http.MethodDelete && len(parts) == 5 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "versions"
}

func validApplicationVersionAbandonmentHTTPInput(r *http.Request) bool {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		return false
	}
	if r.Body == nil || r.Body == http.NoBody {
		return true
	}
	var one [1]byte
	n, err := r.Body.Read(one[:])
	return n == 0 && errors.Is(err, io.EOF)
}

func applicationVersionManagementOperation(r *http.Request) string {
	if r.Method == http.MethodPost {
		return applicationversionv1.OperationApplicationVersionListApplicationVersions
	}
	if strings.HasSuffix(r.URL.Path, "/script-candidates") {
		return applicationversionv1.OperationApplicationVersionListApplicationScriptCandidates
	}
	return applicationversionv1.OperationApplicationVersionGetApplicationVersion
}

func isApplicationOperationsRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if r.Method == http.MethodGet && len(parts) == 4 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "platform-availability" {
		return true
	}
	return r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "v1" && parts[1] == "applications" && (strings.HasSuffix(parts[2], ":suspend") || strings.HasSuffix(parts[2], ":restore"))
}

func isApplicationArchivalRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if r.Method == http.MethodGet && len(parts) == 4 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "archive-state" {
		return true
	}
	return r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "v1" && parts[1] == "applications" && (strings.HasSuffix(parts[2], ":archive") || strings.HasSuffix(parts[2], ":unarchive"))
}

func applicationOperationsOperation(r *http.Request) string {
	if strings.HasSuffix(r.URL.Path, ":suspend") {
		return applicationoperationsv1.OperationApplicationOperationsServiceSuspendApplication
	}
	if strings.HasSuffix(r.URL.Path, ":restore") {
		return applicationoperationsv1.OperationApplicationOperationsServiceRestoreApplication
	}
	return applicationoperationsv1.OperationApplicationOperationsServiceGetApplicationPlatformAvailability
}

func applicationClosureOperation(r *http.Request) string {
	if strings.HasSuffix(r.URL.Path, ":close") {
		return applicationclosurev1.OperationApplicationClosureServiceCloseApplication
	}
	if strings.HasSuffix(r.URL.Path, "/closure-preview") {
		return applicationclosurev1.OperationApplicationClosureServiceGetApplicationClosurePreview
	}
	return applicationclosurev1.OperationApplicationClosureServiceGetApplicationClosure
}

func applicationClosureSafeErrorEncoder(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	converted := kerrors.FromError(err)
	if _, ok := applicationclosurev1.ErrorReason_value[converted.Reason]; !ok {
		reason, message := "ERROR_REASON_INVALID_APPLICATION_ID", "application closure request is invalid"
		if strings.HasSuffix(r.URL.Path, ":close") {
			reason, message = "ERROR_REASON_INVALID_CLOSE_CONFIRMATION", "application close command is invalid"
		}
		if converted.Code != http.StatusBadRequest {
			reason, message = "ERROR_REASON_INTERNAL", "internal failure"
		}
		err = kerrors.New(int(converted.Code), reason, message)
	}
	khttp.DefaultErrorEncoder(w, r, err)
}

func applicationAdminTransferSafeErrorEncoder(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	converted := kerrors.FromError(err)
	if _, ok := applicationadmintransferv1.ErrorReason_value[converted.Reason]; !ok {
		reason := "ERROR_REASON_INVALID_TRANSFER_ID"
		message := "application administrator transfer request is invalid"
		if strings.HasSuffix(r.URL.Path, ":accept") {
			reason = "ERROR_REASON_INVALID_CONFIDENTIAL_CREDENTIAL_HANDLING"
		} else if strings.HasSuffix(r.URL.Path, "/admin-transfers") {
			reason = "ERROR_REASON_INVALID_TARGET_AUTH_ID"
		}
		if converted.Code != http.StatusBadRequest {
			reason, message = "ERROR_REASON_INTERNAL", "internal failure"
		}
		err = kerrors.New(int(converted.Code), reason, message)
		converted = kerrors.FromError(err)
	}
	switch converted.Reason {
	case "ERROR_REASON_APPLICATION_QUOTA_EXCEEDED",
		"ERROR_REASON_APPLICATION_ADMIN_TRANSFER_EXPIRED",
		"ERROR_REASON_APPLICATION_ADMIN_TRANSFER_NOT_PENDING",
		"ERROR_REASON_ACCOUNT_OWNER_EXIT_IN_PROGRESS":
		err = kerrors.New(http.StatusConflict, converted.Reason, converted.Message)
	case "ERROR_REASON_SOURCE_DEVELOPER_INELIGIBLE", "ERROR_REASON_TARGET_DEVELOPER_INELIGIBLE":
		err = kerrors.New(http.StatusUnprocessableEntity, converted.Reason, converted.Message)
	}
	khttp.DefaultErrorEncoder(w, r, err)
}

func isApplicationAdminTransferRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) == 4 && parts[0] == "v1" && parts[1] == "applications" {
		return r.Method == http.MethodGet && parts[3] == "ownership" || r.Method == http.MethodPost && parts[3] == "admin-transfers"
	}
	if len(parts) != 3 || parts[0] != "v1" || parts[1] != "application-admin-transfers" {
		return false
	}
	return r.Method == http.MethodGet && !strings.Contains(parts[2], ":") ||
		r.Method == http.MethodPost && (strings.HasSuffix(parts[2], ":accept") || strings.HasSuffix(parts[2], ":reject") || strings.HasSuffix(parts[2], ":cancel"))
}

func applicationAdminTransferOperation(r *http.Request) string {
	switch {
	case strings.HasSuffix(r.URL.Path, "/ownership"):
		return applicationadmintransferv1.OperationApplicationAdminTransferServiceGetApplicationOwnership
	case strings.HasSuffix(r.URL.Path, "/admin-transfers"):
		return applicationadmintransferv1.OperationApplicationAdminTransferServiceInitiateApplicationAdminTransfer
	case strings.HasSuffix(r.URL.Path, ":accept"):
		return applicationadmintransferv1.OperationApplicationAdminTransferServiceAcceptApplicationAdminTransfer
	case strings.HasSuffix(r.URL.Path, ":reject"):
		return applicationadmintransferv1.OperationApplicationAdminTransferServiceRejectApplicationAdminTransfer
	case strings.HasSuffix(r.URL.Path, ":cancel"):
		return applicationadmintransferv1.OperationApplicationAdminTransferServiceCancelApplicationAdminTransfer
	default:
		return applicationadmintransferv1.OperationApplicationAdminTransferServiceGetApplicationAdminTransfer
	}
}

func validApplicationAdminTransferHTTPInput(r *http.Request) bool {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		return false
	}
	if r.Method == http.MethodGet {
		return validTesterRemovalHTTPInput(r)
	}
	if !strings.HasSuffix(r.URL.Path, ":reject") && !strings.HasSuffix(r.URL.Path, ":cancel") {
		return true
	}
	if r.Body == nil {
		return true
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(body) > 4096 {
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if strings.TrimSpace(string(body)) == "" {
		return true
	}
	var value map[string]json.RawMessage
	if json.Unmarshal(body, &value) != nil || len(value) > 1 {
		return false
	}
	raw, present := value["transferId"]
	if !present {
		return len(value) == 0
	}
	var bodyID string
	if json.Unmarshal(raw, &bodyID) != nil {
		return false
	}
	pathID := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")[2]
	pathID = strings.TrimSuffix(strings.TrimSuffix(pathID, ":reject"), ":cancel")
	return bodyID == pathID
}

func isTesterMembershipRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/tester-join-links/") && strings.HasSuffix(r.URL.Path, "/memberships") && strings.Count(r.URL.Path, "/") == 4
}

func isOAuthClientManagementRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) >= 2 && parts[0] == "v1" && parts[1] == "oauth-clients" {
		return true
	}
	return len(parts) >= 4 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "oauth-registrations"
}

func isTesterExitRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return r.Method == http.MethodPost && len(parts) == 5 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "tester-memberships" && strings.HasSuffix(parts[4], ":leave")
}
func validTesterExitHTTPInput(r *http.Request) bool {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		return false
	}
	if r.Body == nil {
		return true
	}
	// No body means no bytes, including whitespace or JSON null.
	body, err := io.ReadAll(io.LimitReader(r.Body, 1))
	return err == nil && len(body) == 0
}

func isTesterRemovalRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return r.Method == http.MethodDelete && len(parts) == 5 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "tester-memberships"
}

func isTesterJoinLinkRevocationRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return r.Method == http.MethodDelete && len(parts) == 5 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "tester-join-links"
}

func validTesterRemovalHTTPInput(r *http.Request) bool {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		return false
	}
	if r.Body == nil {
		return true
	}
	// The operation has no body. A small bound avoids consuming unbounded
	// whitespace; read failures and any data beyond the bound fail closed.
	body, err := io.ReadAll(io.LimitReader(r.Body, 1025))
	return err == nil && len(body) <= 1024 && strings.TrimSpace(string(body)) == ""
}

// Generated bindings decode sensitive JSON before invoking Kratos middleware.
// This narrow filter establishes authentication first; the shared middleware
// still verifies and supplies the trusted use-case identity for both protocols.
func testerMembershipCredentialFilter(verifier *IdentityVerifier) khttp.FilterFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isReviewQueryHTTPRequest(r) || isReviewDecisionHTTPRequest(r) {
				w.Header().Set("Cache-Control", "private, no-store")
			}
			if kind := profileManagementHTTPKind(r); kind != "" {
				w.Header().Set("Cache-Control", "private, no-store")
				operation := profilev1.OperationApplicationProfileRevisionListApplicationProfileRevisions
				if kind == "GET" {
					operation = profilev1.OperationApplicationProfileRevisionGetApplicationProfileRevision
				}
				var identityErr error
				for _, key := range legacyIdentityHeaders {
					if len(r.Header.Values(key)) != 0 {
						identityErr = errIdentityInvalid
					}
				}
				values := r.Header.Values(IdentityHeader)
				if identityErr == nil {
					if len(values) == 0 {
						identityErr = errIdentityRequired
					} else if len(values) != 1 {
						identityErr = errIdentityInvalid
					} else {
						_, identityErr = verifier.Verify(values[0])
					}
				}
				if identityErr != nil {
					credentialSafeErrorEncoder(w, r, toIdentityTransportError(identityErr, operation))
					return
				}
				if !validProfileManagementHTTPInput(r, kind) {
					credentialSafeErrorEncoder(w, r, toTransportError(profiledomain.ErrInvalidProfileManagementQuery))
					return
				}
			}

			if isMyTestApplicationRequest(r) {
				w.Header().Set("Cache-Control", "private, no-store")
				operation := ListMyTestApplicationsGRPCMethod
				if r.URL.Path != "/v1/test-applications:search" {
					operation = GetMyTestApplicationGRPCMethod
				}
				identityErr := error(nil)
				for _, key := range legacyIdentityHeaders {
					if len(r.Header.Values(key)) != 0 {
						identityErr = errIdentityInvalid
					}
				}
				values := r.Header.Values(IdentityHeader)
				if identityErr == nil {
					if len(values) == 0 {
						identityErr = errIdentityRequired
					} else if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
						identityErr = errIdentityInvalid
					} else {
						_, identityErr = verifier.Verify(strings.TrimSpace(values[0]))
					}
				}
				if identityErr != nil {
					credentialSafeErrorEncoder(w, r, toIdentityTransportError(identityErr, operation))
					return
				}
				if !validMyTestApplicationHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, toTransportError(catalogdomain.ErrInvalidMyTestApplicationQuery))
					return
				}
			}
			if isClearTestSlotRequest(r) {
				w.Header().Set("Cache-Control", "private, no-store")
				values := r.Header.Values(IdentityHeader)
				identityErr := error(nil)
				for _, key := range legacyIdentityHeaders {
					if len(r.Header.Values(key)) != 0 {
						identityErr = errIdentityInvalid
					}
				}
				if identityErr == nil {
					if len(values) == 0 {
						identityErr = errIdentityRequired
					} else if len(values) != 1 {
						identityErr = errIdentityInvalid
					} else {
						_, identityErr = verifier.Verify(values[0])
					}
				}
				if identityErr != nil {
					credentialSafeErrorEncoder(w, r, toIdentityTransportError(identityErr, ClearTestSlotGRPCMethod))
					return
				}
				if !validTestClearHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, toTransportError(publicationdomain.ErrInvalidApplicationPublicationRevision))
					return
				}
			}
			if isTesterExitRequest(r) || isTesterManagementRequest(r) || isDecideApplicationProfileReviewRequest(r) || isSubmitApplicationProfileReviewRequest(r) || isTesterMembershipRequest(r) || isTesterRemovalRequest(r) || isTesterJoinLinkRevocationRequest(r) || isTestLaunchResolutionRequest(r) || isRuntimeResolutionRequest(r) || isPublicCatalogRequest(r) || isCreateApplicationProfileRevisionRequest(r) || isUpdateApplicationProfileRevisionRequest(r) || isOAuthClientManagementRequest(r) || isApplicationFilterRequest(r) || isApplicationAdminTransferRequest(r) || isApplicationClosureRequest(r) || isApplicationOperationsRequest(r) || isApplicationVersionManagementRequest(r) || isApplicationVersionAbandonmentRequest(r) {
				w.Header().Set("Cache-Control", "no-store")
				if isReviewDecisionHTTPRequest(r) || isTesterExitRequest(r) || isTesterManagementRequest(r) || isTestLaunchResolutionRequest(r) || isRuntimeResolutionRequest(r) || isPublicCatalogRequest(r) || isApplicationOperationsRequest(r) || isApplicationVersionManagementRequest(r) || isApplicationVersionAbandonmentRequest(r) {
					w.Header().Set("Cache-Control", "private, no-store")
				}
				var identityErr error
				for _, key := range legacyIdentityHeaders {
					for _, value := range r.Header.Values(key) {
						if strings.TrimSpace(value) != "" {
							identityErr = errIdentityInvalid
						}
					}
				}
				if identityErr == nil && (isRuntimeResolutionRequest(r) || isPublicCatalogRequest(r)) {
					values := r.Header.Values(IdentityHeader)
					switch {
					case len(values) == 0:
					case len(values) != 1 || strings.TrimSpace(values[0]) == "":
						identityErr = errIdentityInvalid
					default:
						_, identityErr = verifier.Verify(strings.TrimSpace(values[0]))
					}
				} else if identityErr == nil {
					values := r.Header.Values(IdentityHeader)
					switch {
					case len(values) == 0:
						identityErr = errIdentityRequired
					case len(values) != 1:
						identityErr = errIdentityInvalid
					case strings.TrimSpace(values[0]) == "":
						identityErr = errIdentityRequired
					default:
						_, identityErr = verifier.Verify(strings.TrimSpace(values[0]))
					}
				}
				if identityErr != nil {
					operation := JoinApplicationAsTesterGRPCMethod
					if isTesterExitRequest(r) {
						operation = LeaveApplicationAsTesterGRPCMethod
					}
					if isOAuthClientManagementRequest(r) {
						operation = RegisterOAuthClientGRPCMethod
					}
					if isApplicationFilterRequest(r) {
						switch r.Method {
						case http.MethodGet:
							operation = GetApplicationFilterGRPCMethod
						case http.MethodPut:
							operation = SetApplicationFilterGRPCMethod
						case http.MethodDelete:
							operation = ClearApplicationFilterGRPCMethod
						}
					}
					if isDecideApplicationProfileReviewRequest(r) {
						operation = DecideApplicationProfileReviewGRPCMethod
					}
					if isSubmitApplicationProfileReviewRequest(r) {
						operation = SubmitApplicationProfileReviewGRPCMethod
					}
					if isUpdateApplicationProfileRevisionRequest(r) {
						operation = UpdateApplicationProfileRevisionGRPCMethod
					}
					if isCreateApplicationProfileRevisionRequest(r) {
						operation = CreateApplicationProfileRevisionGRPCMethod
					}
					if isTestLaunchResolutionRequest(r) {
						operation = ResolveTestLaunchTargetGRPCMethod
					}
					if isRuntimeResolutionRequest(r) {
						operation = ResolveLaunchTargetGRPCMethod
					}
					if isPublicCatalogListRequest(r) {
						operation = ListPublicApplicationsGRPCMethod
					} else if isPublicCatalogRequest(r) {
						operation = GetPublicApplicationGRPCMethod
					}
					if isTesterRemovalRequest(r) {
						operation = RemoveApplicationTesterGRPCMethod
					}
					if isTesterJoinLinkRevocationRequest(r) {
						operation = RevokeTesterJoinLinkGRPCMethod
					}
					if isApplicationAdminTransferRequest(r) {
						operation = applicationAdminTransferOperation(r)
					}
					if isApplicationClosureRequest(r) {
						operation = applicationClosureOperation(r)
					}
					if isApplicationOperationsRequest(r) {
						operation = applicationOperationsOperation(r)
					}
					if isTesterManagementRequest(r) {
						operation = testermanagementv1.OperationApplicationTesterManagementServiceGetApplicationTesterManagement
					}
					if isApplicationVersionManagementRequest(r) {
						operation = applicationVersionManagementOperation(r)
					}
					if isApplicationVersionAbandonmentRequest(r) {
						operation = AbandonApplicationVersionGRPCMethod
					}
					credentialSafeErrorEncoder(w, r, toIdentityTransportError(identityErr, operation))
					return
				}
				if isApplicationAdminTransferRequest(r) && !validApplicationAdminTransferHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, transportStatus(codes.InvalidArgument, "ERROR_REASON_INVALID_TRANSFER_ID", "application administrator transfer request is invalid"))
					return
				}
				if isDecideApplicationProfileReviewRequest(r) && !validProfileDecisionHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, invalidProfileDecision())
					return
				}
				if isSubmitApplicationProfileReviewRequest(r) && !validProfileSubmissionHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, invalidProfileSubmission())
					return
				}
				if isUpdateApplicationProfileRevisionRequest(r) {
					if _, err := parseProfileIfMatch(r.Header.Values("If-Match")); err != nil {
						credentialSafeErrorEncoder(w, r, err)
						return
					}
					if !validCreateApplicationProfileRevisionHTTPInput(r) {
						credentialSafeErrorEncoder(w, r, invalidUpdateApplicationProfileRevisionRequest())
						return
					}
				}
				if isCreateApplicationProfileRevisionRequest(r) && !validCreateApplicationProfileRevisionHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, invalidCreateApplicationProfileRevisionRequest())
					return
				}
				if isTestLaunchResolutionRequest(r) && !validTestLaunchHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, invalidResolveTestLaunchRequest())
					return
				}
				if isRuntimeResolutionRequest(r) && !validRuntimeResolutionHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, invalidResolveLaunchTargetRequest())
					return
				}
				if isTesterManagementRequest(r) && !validTesterManagementHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, toTransportError(testerdomain.ErrInvalidApplicationTesterManagementQuery))
					return
				}
				if isPublicCatalogRequest(r) && !validApplicationCatalogHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, invalidApplicationCatalogRequest())
					return
				}
				if isApplicationVersionAbandonmentRequest(r) && !validApplicationVersionAbandonmentHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, transportStatus(codes.InvalidArgument, ReasonInvalidApplicationVersionAbandonment, "application version abandonment is invalid"))
					return
				}
				if isTesterJoinLinkRevocationRequest(r) && !validTesterRemovalHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, invalidRevokeTesterJoinLinkRequest())
					return
				}
				if isTesterExitRequest(r) && !validTesterExitHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, toTransportError(testerdomain.ErrInvalidTesterExitRequest))
					return
				}
				if isTesterRemovalRequest(r) && !validTesterRemovalHTTPInput(r) {
					credentialSafeErrorEncoder(w, r, invalidRemoveTesterRequest())
					return
				}
				if isApplicationFilterRequest(r) && !validApplicationFilterHTTPInput(r) {
					applicationFilterSafeErrorEncoder(w, r, toTransportError(filterInvalidApplicationFilter()))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isClearTestSlotRequest(r *http.Request) bool {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	return r.Method == http.MethodDelete && len(parts) == 6 && parts[0] == "v1" && parts[1] == "applications" && parts[3] == "publications" && parts[5] == "test-slot"
}

func isReviewQueryHTTPRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "v1" && parts[1] == "reviews" {
		return parts[2] == "application-versions:search" || parts[2] == "application-profiles:search"
	}
	if r.Method != http.MethodGet || len(parts) < 7 || parts[0] != "v1" || parts[1] != "applications" || parts[5] != "reviews" {
		return false
	}
	return (len(parts) == 7 && (parts[3] == "versions" || parts[3] == "profile-revisions")) ||
		(len(parts) == 9 && parts[3] == "versions" && parts[7] == "scripts")
}

func isReviewDecisionHTTPRequest(r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return r.Method == http.MethodPost && len(parts) == 8 && parts[0] == "v1" && parts[1] == "applications" &&
		(parts[3] == "versions" || parts[3] == "profile-revisions") && parts[5] == "reviews" && parts[7] == "decision"
}
