package auth

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	actorv1 "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/profile_review_actor_handle"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"iwut-app-center/internal/shared"
)

type actorHandleRPC func(context.Context, *actorv1.BatchGetProfileReviewActorHandlesRequest) (*actorv1.BatchGetProfileReviewActorHandlesResponse, error)

func (f actorHandleRPC) BatchGetProfileReviewActorHandles(ctx context.Context, request *actorv1.BatchGetProfileReviewActorHandlesRequest, _ ...grpc.CallOption) (*actorv1.BatchGetProfileReviewActorHandlesResponse, error) {
	return f(ctx, request)
}

func TestProfileReviewActorDirectoryContract(t *testing.T) {
	ids := []shared.AuthID{"reviewer", "system"}
	reviewer := &actorv1.ProfileReviewActorHandle{AuthId: "reviewer", DeveloperHandle: proto.String("dev-42")}
	system := &actorv1.ProfileReviewActorHandle{AuthId: "system"}
	for _, test := range []struct {
		name    string
		entries []*actorv1.ProfileReviewActorHandle
		valid   bool
	}{
		{"current and absent handles", []*actorv1.ProfileReviewActorHandle{reviewer, system}, true},
		{"misordered IDs", []*actorv1.ProfileReviewActorHandle{system, reviewer}, false},
		{"omitted row", []*actorv1.ProfileReviewActorHandle{reviewer}, false},
		{"unexpected ID", []*actorv1.ProfileReviewActorHandle{reviewer, {AuthId: "other"}}, false},
		{"present but empty", []*actorv1.ProfileReviewActorHandle{reviewer, {AuthId: "system", DeveloperHandle: proto.String("")}}, false},
		{"noncanonical handle", []*actorv1.ProfileReviewActorHandle{reviewer, {AuthId: "system", DeveloperHandle: proto.String("DEV-42")}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			parent, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			parentDeadline, _ := parent.Deadline()
			client := actorHandleRPC(func(ctx context.Context, request *actorv1.BatchGetProfileReviewActorHandlesRequest) (*actorv1.BatchGetProfileReviewActorHandlesResponse, error) {
				deadline, ok := ctx.Deadline()
				if !ok || !deadline.Equal(parentDeadline) || !slices.Equal(request.GetAuthIds(), []string{"reviewer", "system"}) {
					t.Fatalf("request identity order or parent deadline was lost")
				}
				return &actorv1.BatchGetProfileReviewActorHandlesResponse{Entries: test.entries}, nil
			})
			got, err := (&GRPCProfileReviewActorDirectory{client: client}).LookupDeveloperHandles(parent, ids)
			if !test.valid {
				if !errors.Is(err, errMalformedActorHandles) || got != nil {
					t.Fatalf("invalid response yielded %v, %v", got, err)
				}
				return
			}
			if err != nil || len(got) != 1 || got["reviewer"] != "dev-42" {
				t.Fatalf("lookup yielded %v, %v", got, err)
			}
		})
	}
}

func TestProfileReviewActorDirectoryLimitsLookupBudget(t *testing.T) {
	client := actorHandleRPC(func(ctx context.Context, _ *actorv1.BatchGetProfileReviewActorHandlesRequest) (*actorv1.BatchGetProfileReviewActorHandlesResponse, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 250*time.Millisecond {
			t.Fatal("lookup exceeded its independent budget")
		}
		return nil, context.DeadlineExceeded
	})
	_, err := (&GRPCProfileReviewActorDirectory{client: client}).LookupDeveloperHandles(t.Context(), []shared.AuthID{"reviewer"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
