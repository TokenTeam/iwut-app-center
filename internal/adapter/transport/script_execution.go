package transport

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	v1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_distribution"
	kt "github.com/go-kratos/kratos/v2/transport"
	"google.golang.org/grpc/codes"

	"iwut-app-center/internal/script/domain"
	"iwut-app-center/internal/script/port"
	"iwut-app-center/internal/script/usecase"
	"iwut-app-center/internal/shared"
)

const scriptExecutionOperation = "/app_center.v1.script_distribution.ScriptExecutionService/GetScriptExecutionContent"

type ScriptExecutionProofConfig struct {
	Issuer, KeyID, PublicKeyFile string
}

type scriptExecutionVerifier struct {
	issuer, kid string
	key         *rsa.PublicKey
	clock       Clock
}

func loadScriptExecutionVerifier(c ScriptExecutionProofConfig, user *IdentityVerifier, service *ServiceIdentityVerifier) (*scriptExecutionVerifier, error) {
	if c == (ScriptExecutionProofConfig{}) {
		return nil, nil
	}
	if c.Issuer == "" || c.KeyID == "" || c.PublicKeyFile == "" {
		return nil, errors.New("script execution: issuer and dedicated public key configuration are required")
	}
	pem, err := os.ReadFile(c.PublicKeyFile)
	if err != nil {
		return nil, errors.New("script execution: cannot read public key")
	}
	key, err := parseRSAPublicKeyPEM(pem)
	if err != nil || key.N.BitLen() < minimumRSAKeyBits {
		return nil, errors.New("script execution: invalid public key")
	}
	for _, existing := range user.publicKeys {
		if key.Equal(existing) {
			return nil, errors.New("script execution: user signing key reuse")
		}
	}
	if service != nil {
		for _, caller := range service.callers {
			for _, existing := range caller.keys {
				if key.Equal(existing) {
					return nil, errors.New("script execution: service signing key reuse")
				}
			}
		}
	}
	return &scriptExecutionVerifier{issuer: c.Issuer, kid: c.KeyID, key: key, clock: user.clock}, nil
}

type scriptExecutionClaims struct {
	Issuer               string               `json:"iss"`
	Audience             string               `json:"aud"`
	Purpose              string               `json:"purpose"`
	Subject              shared.AuthID        `json:"sub"`
	ClientID             string               `json:"client_id"`
	ApplicationID        shared.ApplicationID `json:"application_id"`
	ApplicationVersionID string               `json:"application_version_id"`
	PublicationRevision  int64                `json:"publication_revision"`
	ProfileRevisionID    string               `json:"profile_revision_id"`
	GrantID              string               `json:"grant_id"`
	GrantRevision        int64                `json:"grant_revision"`
	GrantEpoch           int64                `json:"grant_revocation_epoch"`
	Channel              string               `json:"channel"`
	Major                int32                `json:"rpc_api_major"`
	ClientEpoch          int64                `json:"client_authorization_epoch"`
	IssuedAt             int64                `json:"iat"`
	NotBefore            int64                `json:"nbf"`
	Expires              int64                `json:"exp"`
	JTI                  string               `json:"jti"`
	Binding              struct {
		ScopeName      string            `json:"scope_name"`
		ResourceID     domain.ResourceID `json:"resource_id"`
		VersionID      domain.VersionID  `json:"version_id"`
		Format         string            `json:"content_format"`
		Digest         string            `json:"digest"`
		ByteLength     int64             `json:"byte_length"`
		SourceRevision int64             `json:"source_revision"`
		TargetDigest   string            `json:"target_digest"`
	} `json:"script_binding"`
}

func decodeExecutionJWSPart(part string, out any) bool {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(part)
	if err != nil {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(out) == nil && decoder.Decode(new(any)) == io.EOF
}

func (v *scriptExecutionVerifier) Verify(token string) (port.ScriptExecutionAuthorization, error) {
	var out port.ScriptExecutionAuthorization
	if len(token) > 8*1024 || strings.TrimSpace(token) != token {
		return out, errIdentityInvalid
	}
	parts := strings.Split(token, ".")
	var header joseHeader
	if len(parts) != 3 || !decodeExecutionJWSPart(parts[0], &header) ||
		header.Typ != "iwut-script-execution+jwt" || header.Alg != "RS256" || header.Kid != v.kid {
		return out, errIdentityInvalid
	}
	signature, err := base64.RawURLEncoding.Strict().DecodeString(parts[2])
	signed := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err != nil || rsa.VerifyPKCS1v15(v.key, crypto.SHA256, signed[:], signature) != nil {
		return out, errIdentityInvalid
	}
	var c scriptExecutionClaims
	if !decodeExecutionJWSPart(parts[1], &c) || c.Purpose != "SCRIPT_EXECUTION" || c.Issuer != v.issuer ||
		c.Audience != "iwut-app-center" || c.GrantID == "" || c.GrantRevision < 1 || c.GrantEpoch < 1 || c.JTI == "" {
		return out, errIdentityInvalid
	}
	now := v.clock.Now().Unix()
	if c.IssuedAt < now-6 || c.IssuedAt > now+1 || c.NotBefore < c.IssuedAt || c.NotBefore > now+1 ||
		c.Expires <= c.NotBefore || c.Expires-c.IssuedAt > 5 || c.Expires <= now-1 {
		return out, errIdentityInvalid
	}
	b := c.Binding
	if b.ScopeName != "script."+string(b.ResourceID) {
		return out, errIdentityInvalid
	}
	out = port.ScriptExecutionAuthorization{
		Target: domain.ApplicationScriptTarget{ApplicationID: c.ApplicationID, ApplicationVersionID: c.ApplicationVersionID,
			PublicationRevision: c.PublicationRevision, Channel: c.Channel, RPCAPIMajor: c.Major},
		Subject: c.Subject, ClientID: c.ClientID, ClientEpoch: c.ClientEpoch, ProfileRevisionID: c.ProfileRevisionID,
		Descriptor:     domain.ScriptDescriptor{ResourceID: b.ResourceID, VersionID: b.VersionID, Format: b.Format, Digest: b.Digest, ByteLength: b.ByteLength},
		SourceRevision: b.SourceRevision, SourceDigest: b.TargetDigest,
	}
	return out, nil
}

type scriptExecutionProofVerifier interface {
	Verify(string) (port.ScriptExecutionAuthorization, error)
}

type scriptExecutionService struct {
	v1.UnimplementedScriptExecutionServiceServer
	query    *usecase.ScriptDistribution
	verifier scriptExecutionProofVerifier
}

func (s *scriptExecutionService) GetScriptExecutionContent(ctx context.Context, req *v1.GetScriptExecutionContentRequest) (*v1.ApplicationScriptContent, error) {
	tr, ok := kt.FromServerContext(ctx)
	if !ok || tr.Operation() != scriptExecutionOperation || hasLegacyIdentityHeader(ctx) {
		return nil, invalidScriptExecutionProof()
	}
	header := tr.RequestHeader()
	for _, key := range []string{"authorization", "x-iwut-identity", "x-iwut-session", "x-iwut-access-token", "cookie"} {
		if len(header.Values(key)) != 0 {
			return nil, invalidScriptExecutionProof()
		}
	}
	proofs := header.Values("x-iwut-delegation")
	if len(proofs) != 1 {
		return nil, invalidScriptExecutionProof()
	}
	proof, err := s.verifier.Verify(proofs[0])
	if err != nil {
		return nil, invalidScriptExecutionProof()
	}
	if req == nil || len(req.ProtoReflect().GetUnknown()) != 0 ||
		proof.Target.ApplicationID.String() != req.GetApplicationId() || proof.Target.ApplicationVersionID != req.GetApplicationVersionId() ||
		string(proof.Descriptor.ResourceID) != req.GetResourceId() || string(proof.Descriptor.VersionID) != req.GetVersionId() {
		return nil, scriptDistributionError(domain.ErrScriptContentUnavailable)
	}
	result, err := s.query.ReadExecutionContent(ctx, proof)
	if err != nil {
		return nil, scriptDistributionError(err)
	}
	return applicationScriptContentResource(result), nil
}

func invalidScriptExecutionProof() error {
	return transportStatus(codes.Unauthenticated, "SCRIPT_EXECUTION_PROOF_INVALID", "script execution proof required")
}
