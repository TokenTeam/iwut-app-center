package usecase

import (
	"context"
	"slices"

	application "iwut-app-center/internal/application/domain"
	pd "iwut-app-center/internal/profile/domain"
	"iwut-app-center/internal/shared"
)

type ListProfileReviewWorkspaceQuery struct {
	Source        pd.ProfileReviewWorkspaceSource
	ApplicationID *string
	NameContains  *string
	PageSize      int32
	PageToken     string
}

func AuthorizeProfileReviewWorkspace(identity shared.TrustedIdentity, source pd.ProfileReviewWorkspaceSource, history bool) error {
	if !identity.AuthID.IsValid() {
		return pd.ErrReviewerIdentityRequired
	}
	canReview := slices.Contains(identity.Permissions, pd.ProfileReviewPermission)
	canReadHistory := slices.Contains(identity.Permissions, pd.ProfileReviewHistoryPermission)
	if !canReview && !canReadHistory {
		return pd.ErrApplicationProfileReviewPermissionRequired
	}
	switch source {
	case pd.ProfileReviewWorkspacePending:
		if history {
			return pd.ErrInvalidApplicationProfileReviewQuery
		}
		if canReview {
			return nil
		}
	case pd.ProfileReviewWorkspaceMine:
		if canReview {
			return nil
		}
	case pd.ProfileReviewWorkspaceAll:
		if canReadHistory {
			return nil
		}
	default:
		return pd.ErrInvalidApplicationProfileReviewQuery
	}
	return pd.ErrApplicationProfileReviewPermissionRequired
}

func (q *ProfileReviewQuery) ListWorkspace(ctx context.Context, identity shared.TrustedIdentity, input ListProfileReviewWorkspaceQuery) (*pd.ProfileReviewWorkspacePage, error) {
	if err := AuthorizeProfileReviewWorkspace(identity, input.Source, false); err != nil {
		return nil, err
	}
	query := pd.ProfileReviewWorkspaceQuery{Source: input.Source, PageSize: input.PageSize, PageToken: input.PageToken}
	if query.PageSize == 0 {
		query.PageSize = ProfileReviewQueryDefaultPageSize
	}
	if query.PageSize < 1 || query.PageSize > ProfileReviewQueryMaxPageSize || input.ApplicationID != nil && input.NameContains != nil {
		return nil, pd.ErrInvalidApplicationProfileReviewQuery
	}
	if len(query.PageToken) > ProfileReviewQueryMaxTokenBytes {
		return nil, pd.ErrInvalidApplicationProfileReviewPageToken
	}
	if input.ApplicationID != nil {
		id, valid := shared.ParseApplicationID(*input.ApplicationID)
		if !valid {
			return nil, pd.ErrInvalidApplicationProfileReviewQuery
		}
		query.ApplicationID = id
	}
	if input.NameContains != nil {
		name, err := pd.NewApplicationDisplayName(*input.NameContains)
		if err != nil {
			return nil, pd.ErrInvalidApplicationProfileReviewQuery
		}
		query.NameContains = name.String()
		if technicalName, err := application.NewApplicationName(query.NameContains); err == nil {
			query.TechnicalNameContains = technicalName.Key()
		}
	}
	if q == nil || q.repository == nil {
		return nil, pd.NewInternalError(nil)
	}
	page, err := q.repository.ListWorkspace(ctx, identity.AuthID, query)
	if err != nil {
		return nil, mapProfileQueryError(err)
	}
	if page == nil {
		return nil, pd.ErrApplicationProfileReviewStateInconsistent
	}
	return page, nil
}

func (q *ProfileReviewQuery) GetHistory(ctx context.Context, identity shared.TrustedIdentity, source pd.ProfileReviewWorkspaceSource, applicationID, revisionID, reviewID string) (*pd.ProfileReviewHistoryDetail, error) {
	if err := AuthorizeProfileReviewWorkspace(identity, source, true); err != nil {
		return nil, err
	}
	app, valid := shared.ParseApplicationID(applicationID)
	revision, review := pd.ApplicationProfileRevisionID(revisionID), pd.ApplicationProfileReviewID(reviewID)
	if !valid || !revision.IsValid() || !review.IsValid() {
		return nil, pd.ErrApplicationProfileReviewNotFound
	}
	if q == nil || q.repository == nil {
		return nil, pd.NewInternalError(nil)
	}
	detail, err := q.repository.GetHistory(ctx, identity.AuthID, source, app, revision, review)
	if err != nil {
		return nil, mapProfileQueryError(err)
	}
	if detail == nil || detail.Review == nil || detail.Review.Decision() == nil {
		return nil, pd.ErrApplicationProfileReviewStateInconsistent
	}
	return detail, nil
}
