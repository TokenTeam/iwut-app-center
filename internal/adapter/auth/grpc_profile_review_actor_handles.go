package auth

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	actorv1 "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/profile_review_actor_handle"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	profileport "iwut-app-center/internal/profile/port"
	"iwut-app-center/internal/shared"
)

const profileReviewActorLookupTimeout = 250 * time.Millisecond

var (
	canonicalDeveloperHandle = regexp.MustCompile(`^[a-z][a-z0-9_-]{2,31}$`)
	errMalformedActorHandles = errors.New("invalid Auth profile review actor handle response")
)

type GRPCProfileReviewActorDirectory struct {
	client actorv1.ProfileReviewActorHandleDirectoryClient
}

func NewGRPCProfileReviewActorDirectory(connection *grpc.ClientConn) *GRPCProfileReviewActorDirectory {
	return &GRPCProfileReviewActorDirectory{client: actorv1.NewProfileReviewActorHandleDirectoryClient(connection)}
}

func (d *GRPCProfileReviewActorDirectory) LookupDeveloperHandles(ctx context.Context, ids []shared.AuthID) (map[shared.AuthID]string, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return nil, errors.New("invalid profile review actor batch size")
	}
	values := make([]string, 0, len(ids))
	for _, id := range ids {
		value := id.String()
		if len(value) == 0 || len(value) > 256 || !utf8.ValidString(value) || strings.TrimSpace(value) != value {
			return nil, errors.New("invalid profile review actor ID")
		}
		values = append(values, value)
	}
	lookup, cancel := context.WithTimeout(ctx, profileReviewActorLookupTimeout)
	defer cancel()

	response, err := d.client.BatchGetProfileReviewActorHandles(lookup, &actorv1.BatchGetProfileReviewActorHandlesRequest{AuthIds: values})
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "profile review actor lookup failed", "grpc.code", status.Code(err).String(), "batch_size", len(ids))
		}
		return nil, err
	}
	handles, err := profileReviewActorHandleMap(ids, response)
	if err != nil {
		slog.WarnContext(ctx, "profile review actor lookup failed", "error.type", "invalid_response", "batch_size", len(ids))
	}
	return handles, err
}

func profileReviewActorHandleMap(ids []shared.AuthID, response *actorv1.BatchGetProfileReviewActorHandlesResponse) (map[shared.AuthID]string, error) {
	if response == nil || len(response.GetEntries()) != len(ids) {
		return nil, errMalformedActorHandles
	}
	handles := make(map[shared.AuthID]string, len(ids))
	for i, entry := range response.GetEntries() {
		if entry == nil || entry.GetAuthId() != ids[i].String() {
			return nil, errMalformedActorHandles
		}
		if entry.DeveloperHandle != nil {
			handle := entry.GetDeveloperHandle()
			if !canonicalDeveloperHandle.MatchString(handle) {
				return nil, errMalformedActorHandles
			}
			handles[ids[i]] = handle
		}
	}
	return handles, nil
}

var _ profileport.ReviewDecisionActorDirectory = (*GRPCProfileReviewActorDirectory)(nil)
