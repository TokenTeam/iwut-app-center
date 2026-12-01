package transport

import (
	"context"

	pb "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_profile_review_query"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	pd "iwut-app-center/internal/profile/domain"
	profile "iwut-app-center/internal/profile/usecase"
	"iwut-app-center/internal/shared"
)

type applicationProfileReviewWorkspaceHandler interface {
	ListWorkspace(context.Context, shared.TrustedIdentity, profile.ListProfileReviewWorkspaceQuery) (*pd.ProfileReviewWorkspacePage, error)
	GetHistory(context.Context, shared.TrustedIdentity, pd.ProfileReviewWorkspaceSource, string, string, string) (*pd.ProfileReviewHistoryDetail, error)
}

type ApplicationProfileReviewWorkspaceService struct {
	pb.UnimplementedApplicationProfileReviewWorkspaceServiceServer
	handler applicationProfileReviewWorkspaceHandler
}

var _ pb.ApplicationProfileReviewWorkspaceServiceHTTPServer = (*ApplicationProfileReviewWorkspaceService)(nil)

func profileWorkspaceSource(value pb.ProfileReviewWorkspaceSource) pd.ProfileReviewWorkspaceSource {
	return pd.ProfileReviewWorkspaceSource(pb.ProfileReviewWorkspaceSource_name[int32(value)])
}

func (s *ApplicationProfileReviewWorkspaceService) ListApplicationProfileReviewWorkspace(ctx context.Context, request *pb.ListApplicationProfileReviewWorkspaceRequest) (*pb.ApplicationProfileReviewWorkspacePage, error) {
	identity, _ := trustedIdentityFromContext(ctx)
	input := request.GetQuery()
	source := profileWorkspaceSource(input.GetSource())
	if err := profile.AuthorizeProfileReviewWorkspace(identity, source, false); err != nil {
		return nil, toTransportError(err)
	}
	if len(request.ProtoReflect().GetUnknown()) != 0 || len(input.ProtoReflect().GetUnknown()) != 0 {
		return nil, toTransportError(pd.ErrInvalidApplicationProfileReviewQuery)
	}
	query := profile.ListProfileReviewWorkspaceQuery{Source: source, PageSize: input.GetPageSize(), PageToken: input.GetPageToken()}
	switch selector := input.GetSelector().(type) {
	case *pb.ListApplicationProfileReviewWorkspaceQuery_NameContains:
		query.NameContains = &selector.NameContains
	case *pb.ListApplicationProfileReviewWorkspaceQuery_ApplicationId:
		query.ApplicationID = &selector.ApplicationId
	}
	page, err := s.handler.ListWorkspace(ctx, identity, query)
	if err != nil {
		return nil, toTransportError(err)
	}
	out := &pb.ApplicationProfileReviewWorkspacePage{
		Items:         make([]*pb.ApplicationProfileReviewWorkspaceItem, 0, len(page.Items)),
		NextPageToken: page.NextPageToken, AsOf: timestamppb.New(page.AsOf),
	}
	for _, item := range page.Items {
		row := &pb.ApplicationProfileReviewWorkspaceItem{
			ApplicationId: item.ApplicationID, ApplicationName: item.ApplicationName, ProfileRevisionId: item.ProfileRevisionID,
			Sequence: item.Sequence, SubmittedDisplayName: item.SubmittedDisplayName, ProfileReviewId: item.ProfileReviewID,
			Attempt: item.Attempt, SubmittedAt: timestamppb.New(item.SubmittedAt),
		}
		if item.NameMatch != "" {
			match := pb.ProfileReviewWorkspaceNameMatch(pb.ProfileReviewWorkspaceNameMatch_value[string(item.NameMatch)])
			row.NameMatch = &match
		}
		if item.Pending != nil {
			row.State = &pb.ApplicationProfileReviewWorkspaceItem_Pending{Pending: profileEligibilityResponse(*item.Pending)}
		} else {
			decision := item.Decided
			projected := &pb.ProfileReviewWorkspaceDecision{
				Outcome:   pb.ProfileReviewWorkspaceOutcome(pb.ProfileReviewWorkspaceOutcome_value[string(decision.Outcome)]),
				DecidedBy: decision.DecidedBy.String(), DecidedAt: timestamppb.New(decision.DecidedAt),
			}
			if decision.DecidedByDeveloperHandle != "" {
				projected.DecidedByDeveloperHandle = proto.String(decision.DecidedByDeveloperHandle)
			}
			row.State = &pb.ApplicationProfileReviewWorkspaceItem_Decided{Decided: projected}
		}
		out.Items = append(out.Items, row)
	}
	return out, nil
}

func (s *ApplicationProfileReviewWorkspaceService) GetApplicationProfileReviewHistory(ctx context.Context, request *pb.GetApplicationProfileReviewHistoryRequest) (*pb.ApplicationProfileReviewHistoryDetail, error) {
	identity, _ := trustedIdentityFromContext(ctx)
	source := profileWorkspaceSource(request.GetSource())
	if err := profile.AuthorizeProfileReviewWorkspace(identity, source, true); err != nil {
		return nil, toTransportError(err)
	}
	if len(request.ProtoReflect().GetUnknown()) != 0 {
		return nil, toTransportError(pd.ErrInvalidApplicationProfileReviewQuery)
	}
	detail, err := s.handler.GetHistory(ctx, identity, source, request.GetApplicationId(), request.GetProfileRevisionId(), request.GetProfileReviewId())
	if err != nil {
		return nil, toTransportError(err)
	}
	out := &pb.ApplicationProfileReviewHistoryDetail{
		ApplicationName: detail.ApplicationName, Sequence: detail.Sequence, Review: applicationProfileReviewResponse(detail.Review),
		ReviewPolicy: &pb.ProfileReviewPolicyContext{
			Version: detail.ReviewPolicy.Version, RequiredCheckIds: append([]string(nil), detail.ReviewPolicy.RequiredCheckIDs...),
			RequiredCheckDefinitions: profileReviewCheckDefinitionsResponse(detail.ReviewPolicy.RequiredCheckDefinitions),
		},
		AsOf: timestamppb.New(detail.AsOf),
	}
	if detail.DecidedByDeveloperHandle != "" {
		out.DecidedByDeveloperHandle = proto.String(detail.DecidedByDeveloperHandle)
	}
	return out, nil
}
