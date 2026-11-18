package transport

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	kratoserrors "github.com/go-kratos/kratos/v2/errors"
	kratostransport "github.com/go-kratos/kratos/v2/transport"
	"google.golang.org/protobuf/types/known/timestamppb"

	applicationversionv1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_version"
	"iwut-app-center/internal/shared"
	versiondomain "iwut-app-center/internal/version/domain"
	versionusecase "iwut-app-center/internal/version/usecase"
)

type CreateApplicationVersionHandler interface {
	Handle(
		ctx context.Context,
		identity versionusecase.DeveloperIdentity,
		command versionusecase.CreateApplicationVersionCommand,
	) (*versiondomain.ApplicationVersion, error)
}

type UpdateDraftApplicationVersionHandler interface {
	Handle(
		ctx context.Context,
		identity versionusecase.DeveloperIdentity,
		applicationID shared.ApplicationID,
		versionID versiondomain.ApplicationVersionID,
		command versionusecase.UpdateDraftApplicationVersionCommand,
	) (*versiondomain.ApplicationVersion, error)
}

type ApplicationVersionManagementQueryHandler interface {
	ListScriptCandidates(context.Context, shared.DeveloperIdentity, string, *int32, string) (*versiondomain.ApplicationScriptCandidatePage, error)
	List(context.Context, shared.AuthenticatedUserIdentity, versionusecase.ListApplicationVersionsQuery) (*versiondomain.OwnedVersionPage, error)
	Get(context.Context, shared.AuthenticatedUserIdentity, string, string) (*versiondomain.OwnedVersionDetail, error)
}

type AbandonApplicationVersionDraftHandler interface {
	Handle(context.Context, shared.AuthenticatedUserIdentity, versionusecase.AbandonApplicationVersionDraftCommand) (*versiondomain.AbandonApplicationVersionDraftResult, error)
}

type ApplicationVersionService struct {
	applicationversionv1.UnimplementedApplicationVersionServer
	createHandler  CreateApplicationVersionHandler
	updateHandler  UpdateDraftApplicationVersionHandler
	queryHandler   ApplicationVersionManagementQueryHandler
	abandonHandler AbandonApplicationVersionDraftHandler
}

func NewApplicationVersionServiceWithQuery(createHandler CreateApplicationVersionHandler, updateHandler UpdateDraftApplicationVersionHandler, queryHandler ApplicationVersionManagementQueryHandler) *ApplicationVersionService {
	return &ApplicationVersionService{createHandler: createHandler, updateHandler: updateHandler, queryHandler: queryHandler}
}

func NewApplicationVersionServiceWithQueryAndAbandonment(createHandler CreateApplicationVersionHandler, updateHandler UpdateDraftApplicationVersionHandler, queryHandler ApplicationVersionManagementQueryHandler, abandonHandler AbandonApplicationVersionDraftHandler) *ApplicationVersionService {
	return &ApplicationVersionService{createHandler: createHandler, updateHandler: updateHandler, queryHandler: queryHandler, abandonHandler: abandonHandler}
}

var _ applicationversionv1.ApplicationVersionHTTPServer = (*ApplicationVersionService)(nil)
var _ applicationversionv1.ApplicationVersionServer = (*ApplicationVersionService)(nil)

func NewApplicationVersionService(
	createHandler CreateApplicationVersionHandler,
	updateHandler UpdateDraftApplicationVersionHandler,
	abandonHandlers ...AbandonApplicationVersionDraftHandler,
) *ApplicationVersionService {
	var abandonHandler AbandonApplicationVersionDraftHandler
	if len(abandonHandlers) == 1 {
		abandonHandler = abandonHandlers[0]
	}
	return &ApplicationVersionService{createHandler: createHandler, updateHandler: updateHandler, abandonHandler: abandonHandler}
}

func (service *ApplicationVersionService) CreateApplicationVersion(
	ctx context.Context,
	request *applicationversionv1.CreateApplicationVersionRequest,
) (*applicationversionv1.CreateApplicationVersionResponse, error) {
	if service == nil || service.createHandler == nil {
		return nil, toTransportError(versiondomain.NewInternalError(nil))
	}
	identity, ok := developerIdentityFromContext(ctx)
	if !ok {
		return nil, toTransportError(versiondomain.ErrDeveloperIdentityRequired)
	}
	if identity.DeveloperStatus != shared.DeveloperStatusApproved {
		return nil, toTransportError(versiondomain.ErrDeveloperApprovalRequired)
	}

	if request == nil || len(request.ProtoReflect().GetUnknown()) != 0 {
		return nil, toTransportError(versiondomain.ErrInvalidApplicationScope)
	}
	required, optional, references, err := scopesFromRequest(request.GetScopes())
	if err != nil {
		return nil, toTransportError(err)
	}

	version, err := service.createHandler.Handle(
		ctx,
		shared.DeveloperIdentity{
			AuthID:          identity.AuthID,
			DeveloperStatus: identity.DeveloperStatus,
		},
		versionusecase.CreateApplicationVersionCommand{
			ApplicationID:             request.GetApplicationId(),
			VersionLabel:              request.GetVersionLabel(),
			LaunchURL:                 request.GetLaunchUrl(),
			RPCApiMinVersion:          request.GetRpcApiMinVersion(),
			RPCApiMaxVersionExclusive: request.GetRpcApiMaxVersionExclusive(),
			RequiredCapabilities:      request.GetRequiredCapabilities(),
			RequiredScopes:            required,
			OptionalScopes:            optional,
			ScriptReferences:          references,
			PKCERedirectURIs:          request.GetOauthRedirects().GetPkceRedirectUris(),
			ConfidentialRedirectURIs:  request.GetOauthRedirects().GetConfidentialRedirectUris(),
		},
	)
	if err != nil {
		return nil, toTransportError(err)
	}
	if version == nil {
		return nil, toTransportError(versiondomain.NewInternalError(nil))
	}

	return applicationVersionResponse(version), nil
}

func (service *ApplicationVersionService) UpdateApplicationVersion(
	ctx context.Context,
	request *applicationversionv1.UpdateApplicationVersionRequest,
) (*applicationversionv1.UpdateApplicationVersionResponse, error) {
	if service == nil || service.updateHandler == nil || request == nil {
		return nil, toTransportError(versiondomain.NewInternalError(nil))
	}
	identity, ok := developerIdentityFromContext(ctx)
	if !ok {
		return nil, toTransportError(versiondomain.ErrDeveloperIdentityRequired)
	}
	if identity.DeveloperStatus != shared.DeveloperStatusApproved {
		return nil, toTransportError(versiondomain.ErrDeveloperApprovalRequired)
	}

	expectedRevision, err := expectedRevision(ctx, request.GetExpectedRevision())
	if err != nil {
		return nil, err
	}
	replacement := request.GetReplacement()
	if replacement == nil {
		replacement = &applicationversionv1.DraftApplicationVersionReplacement{}
	}
	applicationID, applicationIDOK := shared.ParseApplicationID(request.GetApplicationId())
	if !applicationIDOK {
		return nil, toTransportError(versiondomain.ErrInvalidApplicationID)
	}
	versionID := versiondomain.ApplicationVersionID(request.GetVersionId())
	if !versionID.IsValid() {
		return nil, toTransportError(versiondomain.ErrApplicationVersionNotFound)
	}

	if len(replacement.ProtoReflect().GetUnknown()) != 0 {
		return nil, toTransportError(versiondomain.ErrInvalidApplicationScope)
	}
	required, optional, references, err := scopesFromRequest(replacement.GetScopes())
	if err != nil {
		return nil, toTransportError(err)
	}

	version, err := service.updateHandler.Handle(
		ctx,
		shared.DeveloperIdentity{AuthID: identity.AuthID, DeveloperStatus: identity.DeveloperStatus},
		applicationID,
		versionID,
		versionusecase.UpdateDraftApplicationVersionCommand{
			ExpectedRevision:          expectedRevision,
			VersionLabel:              replacement.GetVersionLabel(),
			LaunchURL:                 replacement.GetLaunchUrl(),
			RPCApiMinVersion:          replacement.GetRpcApiMinVersion(),
			RPCApiMaxVersionExclusive: replacement.GetRpcApiMaxVersionExclusive(),
			RequiredCapabilities:      replacement.GetRequiredCapabilities(),
			RequiredScopes:            required,
			OptionalScopes:            optional,
			ScriptReferences:          references,
			PKCERedirectURIs:          replacement.GetOauthRedirects().GetPkceRedirectUris(),
			ConfidentialRedirectURIs:  replacement.GetOauthRedirects().GetConfidentialRedirectUris(),
		},
	)
	if err != nil {
		if isHTTP(ctx) && errors.Is(err, versiondomain.ErrApplicationVersionRevisionConflict) {
			return nil, kratoserrors.New(http.StatusPreconditionFailed, ReasonApplicationVersionRevisionConflict, "application version revision conflicts")
		}
		return nil, toTransportError(err)
	}
	if version == nil {
		return nil, toTransportError(versiondomain.NewInternalError(nil))
	}
	return updateApplicationVersionResponse(version), nil
}

func (service *ApplicationVersionService) AbandonApplicationVersionDraft(
	ctx context.Context,
	request *applicationversionv1.AbandonApplicationVersionDraftRequest,
) (*applicationversionv1.AbandonApplicationVersionDraftResponse, error) {
	setPrivateNoStore(ctx)
	if service == nil || service.abandonHandler == nil || request == nil {
		return nil, toTransportError(versiondomain.NewInternalError(nil))
	}
	identity, ok := authenticatedUserIdentityFromContext(ctx)
	if !ok {
		return nil, toTransportError(versiondomain.ErrUserIdentityRequired)
	}
	expected, err := abandonmentExpectedRevision(ctx, request.GetExpectedRevision())
	if err != nil {
		return nil, err
	}
	result, err := service.abandonHandler.Handle(ctx, identity, versionusecase.AbandonApplicationVersionDraftCommand{
		ApplicationID: request.GetApplicationId(), VersionID: request.GetVersionId(), ExpectedRevision: expected,
	})
	if err != nil {
		if isHTTP(ctx) {
			converted := kratoserrors.FromError(toTransportError(err))
			switch {
			case errors.Is(err, versiondomain.ErrApplicationVersionRevisionConflict):
				return nil, kratoserrors.New(http.StatusPreconditionFailed, converted.Reason, converted.Message)
			case errors.Is(err, versiondomain.ErrApplicationVersionNotAbandonable):
				return nil, kratoserrors.New(http.StatusConflict, converted.Reason, converted.Message)
			case errors.Is(err, versiondomain.ErrApplicationVersionAbandonmentNotAllowed):
				return nil, kratoserrors.New(http.StatusUnprocessableEntity, converted.Reason, converted.Message)
			}
		}
		return nil, toTransportError(err)
	}
	if result == nil || result.Abandonment == nil {
		return nil, toTransportError(versiondomain.ErrApplicationVersionAbandonmentStateInconsistent)
	}
	fact := result.Abandonment
	return &applicationversionv1.AbandonApplicationVersionDraftResponse{
		Changed: result.Changed,
		Abandonment: &applicationversionv1.ApplicationVersionAbandonment{
			ApplicationId: fact.ApplicationID().String(), VersionId: fact.VersionID().String(),
			Sequence: fact.Sequence().Int32(), VersionLabel: fact.VersionLabel().String(),
			SourceRevision: fact.SourceRevision(), AbandonedAt: timestamppb.New(fact.AbandonedAt()),
		},
	}, nil
}

func (service *ApplicationVersionService) ListApplicationVersions(ctx context.Context, request *applicationversionv1.ListApplicationVersionsRequest) (*applicationversionv1.OwnedApplicationVersionPage, error) {
	setPrivateNoStore(ctx)
	identity, ok := authenticatedUserIdentityFromContext(ctx)
	if !ok {
		return nil, toTransportError(versiondomain.ErrUserIdentityRequired)
	}
	if service == nil || service.queryHandler == nil || request == nil {
		return nil, toTransportError(versiondomain.NewInternalError(nil))
	}
	query := request.GetQuery()
	if query == nil {
		query = &applicationversionv1.ListApplicationVersionsQuery{}
	}
	var reviewStatus *string
	if query.ReviewStatus != nil {
		value := query.GetReviewStatus()
		reviewStatus = &value
	}
	page, err := service.queryHandler.List(ctx, identity, versionusecase.ListApplicationVersionsQuery{ApplicationID: request.GetApplicationId(), ReviewStatus: reviewStatus, PageSize: query.GetPageSize(), PageToken: query.GetPageToken()})
	if err != nil {
		return nil, toTransportError(err)
	}
	items := make([]*applicationversionv1.OwnedApplicationVersionSummary, len(page.Items))
	for i := range page.Items {
		items[i] = ownedApplicationVersionSummaryResponse(page.Items[i])
	}
	return &applicationversionv1.OwnedApplicationVersionPage{Items: items, NextPageToken: page.NextPageToken, AsOf: timestamppb.New(page.AsOf)}, nil
}

func (service *ApplicationVersionService) GetApplicationVersion(ctx context.Context, request *applicationversionv1.GetApplicationVersionRequest) (*applicationversionv1.OwnedApplicationVersionDetail, error) {
	setPrivateNoStore(ctx)
	identity, ok := authenticatedUserIdentityFromContext(ctx)
	if !ok {
		return nil, toTransportError(versiondomain.ErrUserIdentityRequired)
	}
	if service == nil || service.queryHandler == nil || request == nil {
		return nil, toTransportError(versiondomain.NewInternalError(nil))
	}
	detail, err := service.queryHandler.Get(ctx, identity, request.GetApplicationId(), request.GetVersionId())
	if err != nil {
		return nil, toTransportError(err)
	}
	return &applicationversionv1.OwnedApplicationVersionDetail{Version: ownedApplicationVersionResourceResponse(detail.Version), LatestReview: ownedApplicationVersionLatestReviewResponse(detail.Version.LatestReview), AsOf: timestamppb.New(detail.AsOf)}, nil
}

func ownedApplicationVersionSummaryResponse(version versiondomain.OwnedVersion) *applicationversionv1.OwnedApplicationVersionSummary {
	return &applicationversionv1.OwnedApplicationVersionSummary{VersionId: version.VersionID, ApplicationId: version.ApplicationID, Sequence: version.Sequence, VersionLabel: version.VersionLabel, RpcApiMinVersion: version.RPCApiMinVersion, RpcApiMaxVersionExclusive: version.RPCApiMaxVersionExclusive, ReviewStatus: version.ReviewStatus, Revision: version.Revision, CreatedBy: version.CreatedBy, CreatedAt: timestamppb.New(version.CreatedAt), UpdatedAt: timestamppb.New(version.UpdatedAt), LatestReview: ownedApplicationVersionReviewSummaryResponse(version.LatestReview)}
}

func ownedApplicationVersionReviewSummaryResponse(review *versiondomain.OwnedLatestReview) *applicationversionv1.OwnedApplicationVersionReviewSummary {
	if review == nil {
		return nil
	}
	response := &applicationversionv1.OwnedApplicationVersionReviewSummary{ReviewId: review.ReviewID, Attempt: review.Attempt, Status: review.Status, SubmittedAt: timestamppb.New(review.SubmittedAt)}
	if review.Decision != nil {
		response.DecidedAt = timestamppb.New(review.Decision.DecidedAt)
	}
	if review.DraftRestoration != nil {
		response.RestoredAt = timestamppb.New(review.DraftRestoration.RestoredAt)
	}
	return response
}

func ownedApplicationVersionResourceResponse(version versiondomain.OwnedVersion) *applicationversionv1.OwnedApplicationVersionResource {
	return &applicationversionv1.OwnedApplicationVersionResource{ScriptReferences: scriptDependencyResponses(version.ScriptReferences), VersionId: version.VersionID, ApplicationId: version.ApplicationID, Sequence: version.Sequence, VersionLabel: version.VersionLabel, LaunchUrl: version.LaunchURL, RpcApiMinVersion: version.RPCApiMinVersion, RpcApiMaxVersionExclusive: version.RPCApiMaxVersionExclusive, RequiredCapabilities: append([]string(nil), version.RequiredCapabilities...), RequiredScopes: append([]string(nil), version.RequiredScopes...), OptionalScopes: append([]string(nil), version.OptionalScopes...), OauthRedirects: &applicationversionv1.OAuthRedirectConfiguration{PkceRedirectUris: append([]string(nil), version.PKCERedirectURIs...), ConfidentialRedirectUris: append([]string(nil), version.ConfidentialRedirectURIs...)}, ReviewStatus: version.ReviewStatus, Revision: version.Revision, CreatedBy: version.CreatedBy, CreatedAt: timestamppb.New(version.CreatedAt), UpdatedAt: timestamppb.New(version.UpdatedAt)}
}

func ownedApplicationVersionLatestReviewResponse(review *versiondomain.OwnedLatestReview) *applicationversionv1.OwnedApplicationVersionLatestReview {
	if review == nil {
		return nil
	}
	response := &applicationversionv1.OwnedApplicationVersionLatestReview{ScriptDependencies: scriptDependencyResponses(review.ScriptDependencies), ReviewId: review.ReviewID, Attempt: review.Attempt, Status: review.Status, SubmittedBy: review.SubmittedBy, SubmittedAt: timestamppb.New(review.SubmittedAt)}
	if review.Decision != nil {
		response.Decision = &applicationversionv1.OwnedApplicationVersionReviewDecision{Outcome: review.Decision.Outcome, Reason: review.Decision.Reason, DecidedAt: timestamppb.New(review.Decision.DecidedAt)}
	}
	if review.DraftRestoration != nil {
		response.DraftRestoration = &applicationversionv1.OwnedApplicationVersionDraftRestoration{RestoredAt: timestamppb.New(review.DraftRestoration.RestoredAt)}
	}
	return response
}

func expectedRevision(ctx context.Context, grpcRevision int64) (int64, error) {
	transporter, ok := kratostransport.FromServerContext(ctx)
	if !ok || transporter.Kind() != kratostransport.KindHTTP {
		return grpcRevision, nil
	}
	value := transporter.RequestHeader().Get("If-Match")
	if value == "" {
		return 0, kratoserrors.New(http.StatusPreconditionRequired, ReasonApplicationVersionRevisionRequired, "If-Match is required")
	}
	if len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' || strings.HasPrefix(value, "W/") {
		return 0, toTransportError(versiondomain.ErrApplicationVersionRevisionRequired)
	}
	revision, err := strconv.ParseInt(value[1:len(value)-1], 10, 64)
	if err != nil || revision < 1 {
		return 0, toTransportError(versiondomain.ErrApplicationVersionRevisionRequired)
	}
	return revision, nil
}

func abandonmentExpectedRevision(ctx context.Context, grpcRevision int64) (int64, error) {
	transporter, ok := kratostransport.FromServerContext(ctx)
	if !ok || transporter.Kind() != kratostransport.KindHTTP {
		return grpcRevision, nil
	}
	values := transporter.RequestHeader().Values("If-Match")
	if len(values) == 0 {
		return 0, kratoserrors.New(http.StatusPreconditionRequired, ReasonApplicationVersionRevisionRequired, "If-Match is required")
	}
	if len(values) != 1 {
		return 0, toTransportError(versiondomain.ErrInvalidApplicationVersionAbandonment)
	}
	value := values[0]
	if len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' || strings.HasPrefix(value, "W/") {
		return 0, toTransportError(versiondomain.ErrInvalidApplicationVersionAbandonment)
	}
	digits := value[1 : len(value)-1]
	if digits == "" || digits[0] == '0' {
		return 0, toTransportError(versiondomain.ErrInvalidApplicationVersionAbandonment)
	}
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return 0, toTransportError(versiondomain.ErrInvalidApplicationVersionAbandonment)
		}
	}
	revision, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || revision < 1 {
		return 0, toTransportError(versiondomain.ErrInvalidApplicationVersionAbandonment)
	}
	return revision, nil
}

func isHTTP(ctx context.Context) bool {
	transporter, ok := kratostransport.FromServerContext(ctx)
	return ok && transporter.Kind() == kratostransport.KindHTTP
}

func applicationVersionResponse(version *versiondomain.ApplicationVersion) *applicationversionv1.CreateApplicationVersionResponse {
	capabilityValues := version.RequiredCapabilities()
	capabilities := make([]string, len(capabilityValues))
	for index, capability := range capabilityValues {
		capabilities[index] = string(capability)
	}
	requiredValues := version.RequiredScopes()
	requiredScopes := make([]string, len(requiredValues))
	for index, scope := range requiredValues {
		requiredScopes[index] = string(scope)
	}
	optionalValues := version.OptionalScopes()
	optionalScopes := make([]string, len(optionalValues))
	for index, scope := range optionalValues {
		optionalScopes[index] = string(scope)
	}
	redirects := version.OAuthRedirects()

	return &applicationversionv1.CreateApplicationVersionResponse{
		ScriptReferences:          scriptReferencesResponse(version.ScriptReferences()),
		VersionId:                 version.ID().String(),
		ApplicationId:             version.ApplicationID().String(),
		Sequence:                  version.Sequence().Int32(),
		VersionLabel:              version.VersionLabel().String(),
		LaunchUrl:                 version.LaunchURL().String(),
		RpcApiMinVersion:          version.RPCApiRange().Minimum(),
		RpcApiMaxVersionExclusive: version.RPCApiRange().MaximumExclusive(),
		RequiredCapabilities:      capabilities,
		RequiredScopes:            requiredScopes,
		OptionalScopes:            optionalScopes,
		ReviewStatus:              string(version.ReviewStatus()),
		CreatedBy:                 version.CreatedBy().String(),
		CreatedAt:                 timestamppb.New(version.CreatedAt()),
		Revision:                  version.Revision(),
		UpdatedBy:                 version.UpdatedBy().String(),
		UpdatedAt:                 timestamppb.New(version.UpdatedAt()),
		OauthRedirects: &applicationversionv1.OAuthRedirectConfiguration{
			PkceRedirectUris:         redirects.PKCERedirectURIs(),
			ConfidentialRedirectUris: redirects.ConfidentialRedirectURIs(),
		},
	}
}

func updateApplicationVersionResponse(version *versiondomain.ApplicationVersion) *applicationversionv1.UpdateApplicationVersionResponse {
	created := applicationVersionResponse(version)
	return &applicationversionv1.UpdateApplicationVersionResponse{
		ScriptReferences:          created.GetScriptReferences(),
		VersionId:                 created.GetVersionId(),
		ApplicationId:             created.GetApplicationId(),
		Sequence:                  created.GetSequence(),
		VersionLabel:              created.GetVersionLabel(),
		LaunchUrl:                 created.GetLaunchUrl(),
		RpcApiMinVersion:          created.GetRpcApiMinVersion(),
		RpcApiMaxVersionExclusive: created.GetRpcApiMaxVersionExclusive(),
		RequiredCapabilities:      created.GetRequiredCapabilities(),
		RequiredScopes:            created.GetRequiredScopes(),
		OptionalScopes:            created.GetOptionalScopes(),
		ReviewStatus:              created.GetReviewStatus(),
		CreatedBy:                 created.GetCreatedBy(),
		CreatedAt:                 created.GetCreatedAt(),
		Revision:                  created.GetRevision(),
		UpdatedBy:                 created.GetUpdatedBy(),
		UpdatedAt:                 created.GetUpdatedAt(),
		OauthRedirects:            created.GetOauthRedirects(),
	}
}
