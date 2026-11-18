package transport

import (
	"context"
	"strings"
	"testing"
	"time"

	v1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_distribution"
	kt "github.com/go-kratos/kratos/v2/transport"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"iwut-app-center/internal/script/domain"
	"iwut-app-center/internal/script/port"
	"iwut-app-center/internal/script/usecase"
)

type executionReadFixture struct {
	port.ScriptDistributionRepository
	text  string
	calls int
}

func (r *executionReadFixture) GetScriptExecutionContent(_ context.Context, proof port.ScriptExecutionAuthorization, at time.Time) (domain.ApplicationScriptContent, error) {
	r.calls++
	return domain.ApplicationScriptContent{Target: proof.Target, Content: domain.ScriptContent{Descriptor: proof.Descriptor, Text: r.text, AsOf: at}}, nil
}

func TestScriptExecutionProof_UCAPP053_BRSCR030(t *testing.T) {
	key, public, _ := testKeys()
	now := fixedNow()
	resourceID := "01921211-0000-7000-8000-000000000001"
	versionID := "01921211-0000-7000-8000-000000000002"
	appID := "01921211-0000-7000-8000-000000000003"
	appVersionID := "01921211-0000-7000-8000-000000000004"
	text := " { \"crawler\": \"你好\" }\n"
	content, err := domain.NewContent("json", text)
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{"iss": "https://auth.example.edu", "aud": "iwut-app-center", "purpose": "SCRIPT_EXECUTION",
		"sub": "tester", "client_id": "a1dc8ceb-e935-4d07-894a-94c4f05647ed", "application_id": appID, "application_version_id": appVersionID,
		"publication_revision": 3, "profile_revision_id": appVersionID, "grant_id": "grant", "grant_revision": 2,
		"grant_revocation_epoch": 1, "channel": "TEST", "rpc_api_major": 1, "client_authorization_epoch": 2,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(5 * time.Second).Unix(), "jti": "jti",
		"script_binding": map[string]any{"scope_name": "script." + resourceID, "resource_id": resourceID, "version_id": versionID,
			"content_format": "json", "digest": content.Digest, "byte_length": len(text), "source_revision": 4, "target_digest": strings.Repeat("a", 64)}}
	verifier := &scriptExecutionVerifier{issuer: "https://auth.example.edu", kid: "execution", key: public, clock: fixedClock{now: now}}
	reader := &executionReadFixture{text: text}
	service := scriptExecutionService{query: usecase.NewScriptDistribution(reader, fixedClock{now: now}), verifier: verifier}
	options := tokenOptions{claims: claims, signingKey: key, kid: "execution", typ: "iwut-script-execution+jwt"}
	token := signToken(t, options)
	request := &v1.GetScriptExecutionContentRequest{ApplicationId: appID, ApplicationVersionId: appVersionID, ResourceId: resourceID, VersionId: versionID}
	call := func(headers metadata.MD) (*v1.ApplicationScriptContent, error) {
		ctx := kt.NewServerContext(t.Context(), fakeTransporter{kind: kt.KindGRPC, operation: scriptExecutionOperation, header: grpcHeader{values: headers}})
		return service.GetScriptExecutionContent(ctx, request)
	}
	for _, headers := range []metadata.MD{
		metadata.Pairs("x-iwut-identity", token),
		metadata.Pairs("x-iwut-delegation", token, "x-iwut-delegation", token),
		metadata.Pairs("x-iwut-delegation", token, "x-iwut-session", "session"),
		metadata.Pairs("x-iwut-delegation", token+"x"),
		metadata.Pairs("x-iwut-delegation", signToken(t, tokenOptions{claims: claims, signingKey: key, kid: "execution", typ: "iwut-delegation+jwt"})),
	} {
		if result, err := call(headers); result != nil || status.Code(err) != codes.Unauthenticated {
			t.Fatalf("wrong credential accepted: %v", err)
		}
	}
	verified := metadata.Pairs("x-iwut-delegation", token)
	request.VersionId = resourceID
	if result, err := call(verified); result != nil || status.Code(err) != codes.NotFound || reader.calls != 0 {
		t.Fatalf("mismatched selectors accessed storage: %v", err)
	}
	request.VersionId = versionID

	wrongClientClaims := make(map[string]any, len(claims))
	for name, value := range claims {
		wrongClientClaims[name] = value
	}
	wrongClientClaims["client_id"] = versionID
	wrongClient := options
	wrongClient.claims = wrongClientClaims
	if result, err := call(metadata.Pairs("x-iwut-delegation", signToken(t, wrongClient))); result != nil ||
		status.Code(err) != codes.NotFound || reader.calls != 0 {
		t.Fatalf("UUIDv7 OAuth client claim accessed storage: %v", err)
	}
	if result, err := call(verified); err != nil || result.GetContentText() != text || reader.calls != 1 {
		t.Fatalf("failed to read signed exact content: %v", err)
	}
	reader.text = strings.Replace(text, " ", "\t", 1)
	if result, err := call(verified); result != nil || status.Code(err) != codes.Internal {
		t.Fatalf("changed raw bytes returned: %v", err)
	}
	verifier.clock = fixedClock{now: now.Add(7 * time.Second)}
	if result, err := call(verified); result != nil || status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expired credential accepted: %v", err)
	}
}
