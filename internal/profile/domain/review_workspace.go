package domain

import (
	"time"

	"iwut-app-center/internal/shared"
)

const ProfileReviewHistoryPermission = "app.profile.review.history.read"

type ProfileReviewWorkspaceSource string

const (
	ProfileReviewWorkspacePending ProfileReviewWorkspaceSource = "PENDING"
	ProfileReviewWorkspaceMine    ProfileReviewWorkspaceSource = "MINE"
	ProfileReviewWorkspaceAll     ProfileReviewWorkspaceSource = "ALL"
)

type ProfileReviewWorkspaceQuery struct {
	Source        ProfileReviewWorkspaceSource
	ApplicationID shared.ApplicationID
	NameContains  string
	PageSize      int32
	PageToken     string
}

type ProfileReviewWorkspaceNameMatch string

const (
	ProfileReviewMatchDisplayName   ProfileReviewWorkspaceNameMatch = "SUBMITTED_DISPLAY_NAME"
	ProfileReviewMatchTechnicalName ProfileReviewWorkspaceNameMatch = "APPLICATION_TECHNICAL_NAME"
)

type ProfileReviewWorkspaceItem struct {
	ApplicationID, ApplicationName, ProfileRevisionID, SubmittedDisplayName, ProfileReviewID string
	Sequence, Attempt                                                                        int32
	SubmittedAt                                                                              time.Time
	NameMatch                                                                                ProfileReviewWorkspaceNameMatch
	Pending                                                                                  *ProfileDecisionEligibility
	Decided                                                                                  *ProfileReviewHistoryDecision
}

type ProfileReviewHistoryDecision struct {
	Outcome                  ProfileReviewStatus
	DecidedBy                shared.AuthID
	DecidedAt                time.Time
	DecidedByDeveloperHandle string
}

type ProfileReviewWorkspacePage struct {
	Items         []ProfileReviewWorkspaceItem
	NextPageToken string
	AsOf          time.Time
}

type ProfileReviewHistoryDetail struct {
	ApplicationName          string
	Sequence                 int32
	Review                   *ApplicationProfileReview
	ReviewPolicy             ProfileReviewPolicyContext
	AsOf                     time.Time
	DecidedByDeveloperHandle string
}
