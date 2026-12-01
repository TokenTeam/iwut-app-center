package usecase

import (
	"context"
	"slices"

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
	if input.Source != pd.ProfileReviewWorkspacePending && q.actors != nil {
		q.enrichWorkspaceDecisions(ctx, page)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return page, nil
}

func (q *ProfileReviewQuery) enrichWorkspaceDecisions(ctx context.Context, page *pd.ProfileReviewWorkspacePage) {
	ids := make([]shared.AuthID, 0, len(page.Items))
	seen := make(map[shared.AuthID]struct{}, len(page.Items))
	for _, item := range page.Items {
		if item.Decided == nil {
			continue
		}
		id := item.Decided.DecidedBy
		if _, exists := seen[id]; !exists {
			ids = append(ids, id)
			seen[id] = struct{}{}
		}
	}
	if len(ids) == 0 {
		return
	}
	handles, err := q.actors.LookupDeveloperHandles(ctx, ids)
	if err != nil {
		return
	}
	for i := range page.Items {
		if decision := page.Items[i].Decided; decision != nil {
			decision.DecidedByDeveloperHandle = handles[decision.DecidedBy]
		}
	}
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
	if detail == nil || detail.Review == nil {
		return nil, pd.ErrApplicationProfileReviewStateInconsistent
	}
	decision := detail.Review.Decision()
	if decision == nil {
		return nil, pd.ErrApplicationProfileReviewStateInconsistent
	}
	if q.actors != nil {
		handles, err := q.actors.LookupDeveloperHandles(ctx, []shared.AuthID{decision.DecidedBy})
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		if err == nil {
			detail.DecidedByDeveloperHandle = handles[decision.DecidedBy]
		}
	}
	return detail, nil
}
