package mongo

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"time"

	pd "iwut-app-center/internal/profile/domain"
	pp "iwut-app-center/internal/profile/port"
	"iwut-app-center/internal/shared"
)

const profileReviewWorkspaceCursorPurpose = "iwut-app-center/profile-review-workspace-cursor/v1\x00"

type profileReviewWorkspacePosition struct {
	At time.Time                     `json:"at"`
	ID pd.ApplicationProfileReviewID `json:"id"`
}

func (r *ApplicationProfileReviewQueryRepository) workspaceCursorMAC(raw []byte, actor shared.AuthID, query pd.ProfileReviewWorkspaceQuery) []byte {
	scope, _ := json.Marshal([]string{actor.String(), string(query.Source), query.ApplicationID.String(), query.NameContains})
	mac := hmac.New(sha256.New, r.cursorKey.value[:])
	mac.Write([]byte(profileReviewWorkspaceCursorPurpose))
	mac.Write(scope)
	mac.Write([]byte{0})
	mac.Write(raw)
	return mac.Sum(nil)
}

func (r *ApplicationProfileReviewQueryRepository) encodeWorkspaceCursor(position profileReviewWorkspacePosition, actor shared.AuthID, query pd.ProfileReviewWorkspaceQuery) (string, error) {
	raw, err := json.Marshal(position)
	if err != nil {
		return "", pp.ErrProfileReviewQueryStateInconsistent
	}
	return base64.RawURLEncoding.EncodeToString(append(r.workspaceCursorMAC(raw, actor, query), raw...)), nil
}

func (r *ApplicationProfileReviewQueryRepository) decodeWorkspaceCursor(actor shared.AuthID, query pd.ProfileReviewWorkspaceQuery) (*profileReviewWorkspacePosition, error) {
	token := query.PageToken
	if token == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) <= sha256.Size || base64.RawURLEncoding.EncodeToString(raw) != token {
		return nil, pp.ErrInvalidProfileReviewPageToken
	}
	signature, position := raw[:sha256.Size], raw[sha256.Size:]
	var value profileReviewWorkspacePosition
	if !hmac.Equal(signature, r.workspaceCursorMAC(position, actor, query)) ||
		json.Unmarshal(position, &value) != nil || value.At.IsZero() || !value.ID.IsValid() {
		return nil, pp.ErrInvalidProfileReviewPageToken
	}
	return &value, nil
}
