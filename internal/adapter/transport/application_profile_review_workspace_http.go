package transport

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	pb "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_profile_review_query"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"google.golang.org/protobuf/encoding/protojson"

	pd "iwut-app-center/internal/profile/domain"
	profile "iwut-app-center/internal/profile/usecase"
)

func profileReviewWorkspaceHTTPOperation(r *http.Request) string {
	if r.Method == http.MethodPost && r.URL.Path == "/v1/reviews/application-profiles/workspace:search" {
		return pb.OperationApplicationProfileReviewWorkspaceServiceListApplicationProfileReviewWorkspace
	}
	parts := strings.Split(r.URL.Path, "/")
	if r.Method == http.MethodGet && len(parts) == 9 && parts[1] == "v1" && parts[2] == "applications" &&
		parts[4] == "profile-revisions" && parts[6] == "reviews" && parts[8] == "history" {
		return pb.OperationApplicationProfileReviewWorkspaceServiceGetApplicationProfileReviewHistory
	}
	return ""
}

func profileReviewWorkspaceHTTPFilter(verifier *IdentityVerifier) khttp.FilterFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			operation := profileReviewWorkspaceHTTPOperation(r)
			if operation == "" {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			identity, err := verifyScriptHTTPIdentity(r, verifier)
			if err != nil {
				khttp.DefaultErrorEncoder(w, r, toIdentityTransportError(err, operation))
				return
			}
			if !slices.Contains(identity.Permissions, pd.ProfileReviewPermission) && !slices.Contains(identity.Permissions, pd.ProfileReviewHistoryPermission) {
				khttp.DefaultErrorEncoder(w, r, toTransportError(pd.ErrApplicationProfileReviewPermissionRequired))
				return
			}
			source, validate := profileReviewWorkspaceHTTPInput(w, r)
			if err := profile.AuthorizeProfileReviewWorkspace(identity, source, r.Method == http.MethodGet); err != nil {
				khttp.DefaultErrorEncoder(w, r, toTransportError(err))
				return
			}
			if !validate() {
				khttp.DefaultErrorEncoder(w, r, toTransportError(pd.ErrInvalidApplicationProfileReviewQuery))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Read the source first so the selected permission is checked before the
// remaining filters and target are interpreted.
func profileReviewWorkspaceHTTPInput(w http.ResponseWriter, r *http.Request) (pd.ProfileReviewWorkspaceSource, func() bool) {
	if r.Method == http.MethodGet {
		params, err := url.ParseQuery(r.URL.RawQuery)
		return pd.ProfileReviewWorkspaceSource(params.Get("source")), func() bool {
			if err != nil || len(params) != 1 || len(params["source"]) != 1 {
				return false
			}
			if r.Body == nil {
				return true
			}
			raw, err := io.ReadAll(io.LimitReader(r.Body, 1))
			return err == nil && len(raw) == 0
		}
	}
	if r.Body == nil {
		return "", func() bool { return false }
	}
	reader := http.MaxBytesReader(w, r.Body, 16*1024)
	defer reader.Close()
	raw, readErr := io.ReadAll(reader)
	if readErr != nil || !utf8.Valid(raw) {
		return "", func() bool { return false }
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields["source"] == nil {
		return "", func() bool { return false }
	}
	var selector pb.ListApplicationProfileReviewWorkspaceQuery
	if protojson.Unmarshal(append(append([]byte(`{"source":`), fields["source"]...), '}'), &selector) != nil {
		return "", func() bool { return false }
	}
	return profileWorkspaceSource(selector.GetSource()), func() bool {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" || r.URL.RawQuery != "" || r.URL.ForceQuery {
			return false
		}
		for _, value := range fields {
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return false
			}
		}
		var query pb.ListApplicationProfileReviewWorkspaceQuery
		if protojson.Unmarshal(raw, &query) != nil {
			return false
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		return true
	}
}
