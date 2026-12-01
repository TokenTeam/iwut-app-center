package usecase

import (
	"context"
	"errors"
	"slices"
	"testing"

	profiledomain "iwut-app-center/internal/profile/domain"
	profileport "iwut-app-center/internal/profile/port"
	"iwut-app-center/internal/shared"
)

type fakeProfileReviewQueryRepository struct {
	reviewer      shared.AuthID
	filter        *shared.ApplicationID
	size          int32
	token         string
	page          *profiledomain.PendingProfileReviewPage
	detail        *profiledomain.ProfileReviewDetail
	workspacePage *profiledomain.ProfileReviewWorkspacePage
	err           error
}

func (f *fakeProfileReviewQueryRepository) ListPending(_ context.Context, reviewer shared.AuthID, filter *shared.ApplicationID, size int32, token string) (*profiledomain.PendingProfileReviewPage, error) {
	f.reviewer, f.filter, f.size, f.token = reviewer, filter, size, token
	return f.page, f.err
}

func (f *fakeProfileReviewQueryRepository) Get(context.Context, shared.AuthID, shared.ApplicationID, profiledomain.ApplicationProfileRevisionID, profiledomain.ApplicationProfileReviewID) (*profiledomain.ProfileReviewDetail, error) {
	return f.detail, f.err
}

func (f *fakeProfileReviewQueryRepository) ListWorkspace(context.Context, shared.AuthID, profiledomain.ProfileReviewWorkspaceQuery) (*profiledomain.ProfileReviewWorkspacePage, error) {
	return f.workspacePage, f.err
}

type fakeReviewDecisionActorDirectory struct {
	batches [][]shared.AuthID
	handles map[shared.AuthID]string
	err     error
}

func (f *fakeReviewDecisionActorDirectory) LookupDeveloperHandles(_ context.Context, ids []shared.AuthID) (map[shared.AuthID]string, error) {
	f.batches = append(f.batches, slices.Clone(ids))
	return f.handles, f.err
}

func TestProfileReviewWorkspaceDecisionHandles_BRPRF057(t *testing.T) {
	const reviewer = shared.AuthID("reviewer")
	const system = shared.AuthID("system")
	for _, test := range []struct {
		name       string
		source     profiledomain.ProfileReviewWorkspaceSource
		permission string
		ids        []shared.AuthID
		lookupErr  error
		wantBatch  []shared.AuthID
		wantHandle string
		wantDenied bool
	}{
		{name: "all deduplicates returned decisions", source: profiledomain.ProfileReviewWorkspaceAll, permission: profiledomain.ProfileReviewHistoryPermission, ids: []shared.AuthID{reviewer, system, reviewer}, wantBatch: []shared.AuthID{reviewer, system}, wantHandle: "reviewer-handle"},
		{name: "mine applies the same projection", source: profiledomain.ProfileReviewWorkspaceMine, permission: profiledomain.ProfileReviewPermission, ids: []shared.AuthID{reviewer}, wantBatch: []shared.AuthID{reviewer}, wantHandle: "reviewer-handle"},
		{name: "directory failure preserves original ID", source: profiledomain.ProfileReviewWorkspaceAll, permission: profiledomain.ProfileReviewHistoryPermission, ids: []shared.AuthID{reviewer}, lookupErr: errors.New("directory unavailable"), wantBatch: []shared.AuthID{reviewer}},
		{name: "empty page skips lookup", source: profiledomain.ProfileReviewWorkspaceAll, permission: profiledomain.ProfileReviewHistoryPermission},
		{name: "pending skips lookup", source: profiledomain.ProfileReviewWorkspacePending, permission: profiledomain.ProfileReviewPermission},
		{name: "denied skips lookup", source: profiledomain.ProfileReviewWorkspaceAll, permission: profiledomain.ProfileReviewPermission, ids: []shared.AuthID{reviewer}, wantDenied: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &fakeProfileReviewQueryRepository{workspacePage: &profiledomain.ProfileReviewWorkspacePage{NextPageToken: "same-token"}}
			for _, id := range test.ids {
				repo.workspacePage.Items = append(repo.workspacePage.Items, profiledomain.ProfileReviewWorkspaceItem{
					Decided: &profiledomain.ProfileReviewHistoryDecision{DecidedBy: id},
				})
			}
			directory := &fakeReviewDecisionActorDirectory{handles: map[shared.AuthID]string{reviewer: "reviewer-handle"}, err: test.lookupErr}
			query := NewProfileReviewQuery(repo, directory)
			identity := shared.TrustedIdentity{AuthID: reviewer, Permissions: []string{test.permission}}
			page, err := query.ListWorkspace(t.Context(), identity, ListProfileReviewWorkspaceQuery{Source: test.source})
			if test.wantDenied {
				if !errors.Is(err, profiledomain.ErrApplicationProfileReviewPermissionRequired) || len(directory.batches) != 0 {
					t.Fatalf("denied response called directory: %v, %v", err, directory.batches)
				}
				return
			}
			if err != nil || page.NextPageToken != "same-token" || len(page.Items) != len(test.ids) {
				t.Fatalf("history page changed: %+v, %v", page, err)
			}
			if test.wantBatch == nil {
				if len(directory.batches) != 0 {
					t.Fatalf("unexpected directory lookup: %v", directory.batches)
				}
			} else if len(directory.batches) != 1 || !slices.Equal(directory.batches[0], test.wantBatch) {
				t.Fatalf("batches = %v, want one batch %v", directory.batches, test.wantBatch)
			}
			for i, id := range test.ids {
				want := ""
				if id == reviewer {
					want = test.wantHandle
				}
				got := page.Items[i].Decided
				if got.DecidedBy != id || got.DecidedByDeveloperHandle != want {
					t.Fatalf("decision %d = %+v, want %v with %q", i, got, id, want)
				}
			}
		})
	}
}

func (f *fakeProfileReviewQueryRepository) GetHistory(context.Context, shared.AuthID, profiledomain.ProfileReviewWorkspaceSource, shared.ApplicationID, profiledomain.ApplicationProfileRevisionID, profiledomain.ApplicationProfileReviewID) (*profiledomain.ProfileReviewHistoryDetail, error) {
	return nil, f.err
}

func TestProfileReviewQuery_BRPRF041_BRPRF045(t *testing.T) {
	repository := &fakeProfileReviewQueryRepository{page: &profiledomain.PendingProfileReviewPage{Items: []profiledomain.PendingProfileReviewSummary{}}}
	query := NewProfileReviewQuery(repository, nil)
	identity := shared.TrustedIdentity{AuthID: "reviewer", Permissions: []string{profiledomain.ProfileReviewPermission}}
	page, err := query.List(t.Context(), identity, ListPendingProfileReviewsQuery{})
	if err != nil || page == nil || repository.reviewer != "reviewer" || repository.size != ProfileReviewQueryDefaultPageSize {
		t.Fatalf("page=%#v repository=%#v err=%v", page, repository, err)
	}
	if _, err = query.List(t.Context(), shared.TrustedIdentity{AuthID: "reviewer", Permissions: []string{"app.version.review"}}, ListPendingProfileReviewsQuery{}); !errors.Is(err, profiledomain.ErrApplicationProfileReviewPermissionRequired) {
		t.Fatalf("wrong permission err=%v", err)
	}
	if _, err = query.List(t.Context(), shared.TrustedIdentity{}, ListPendingProfileReviewsQuery{}); !errors.Is(err, profiledomain.ErrReviewerIdentityRequired) {
		t.Fatalf("missing identity err=%v", err)
	}
	if _, err = query.List(t.Context(), identity, ListPendingProfileReviewsQuery{PageSize: ProfileReviewQueryMaxPageSize + 1}); !errors.Is(err, profiledomain.ErrInvalidApplicationProfileReviewQuery) {
		t.Fatalf("page size err=%v", err)
	}
}

func TestProfileReviewQueryMapsRepositoryErrors_BRPRF046(t *testing.T) {
	identity := shared.TrustedIdentity{AuthID: "reviewer", Permissions: []string{profiledomain.ProfileReviewPermission}}
	for _, testCase := range []struct{ source, want error }{
		{profileport.ErrInvalidProfileReviewPageToken, profiledomain.ErrInvalidApplicationProfileReviewPageToken},
		{profileport.ErrProfileReviewQueryNotFound, profiledomain.ErrApplicationProfileReviewNotFound},
		{profileport.ErrProfileReviewQueryStateInconsistent, profiledomain.ErrApplicationProfileReviewStateInconsistent},
		{errors.New("storage"), profiledomain.NewInternalError(nil)},
	} {
		repository := &fakeProfileReviewQueryRepository{err: testCase.source}
		_, err := NewProfileReviewQuery(repository, nil).List(t.Context(), identity, ListPendingProfileReviewsQuery{})
		if !errors.Is(err, testCase.want) {
			t.Fatalf("source=%v err=%v want=%v", testCase.source, err, testCase.want)
		}
	}
}
