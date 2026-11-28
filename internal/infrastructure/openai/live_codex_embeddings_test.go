package openai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zentrola/zentrola/internal/domain/catalog"
	"github.com/zentrola/zentrola/internal/infrastructure/config"
	"github.com/zentrola/zentrola/internal/infrastructure/openaicodex"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres"
	"github.com/zentrola/zentrola/internal/infrastructure/provider"
	"github.com/zentrola/zentrola/internal/infrastructure/security"
)

// TestLiveCodexSubscriptionEmbeddings probes official endpoints with one configured
// Codex subscription. It is opt-in because it sends a real upstream request.
// The test reads the database but never changes it or prints credentials or response bodies.
func TestLiveCodexSubscriptionEmbeddings(t *testing.T) {
	if os.Getenv("ZENTROLA_LIVE_CODEX_EMBEDDINGS") != "1" {
		t.Skip("set ZENTROLA_LIVE_CODEX_EMBEDDINGS=1 to probe official endpoints")
	}
	configPath := strings.TrimSpace(os.Getenv("ZENTROLA_LIVE_CONFIG"))
	resourceID, err := strconv.ParseInt(os.Getenv("ZENTROLA_LIVE_CODEX_RESOURCE_ID"), 10, 64)
	if configPath == "" || err != nil || resourceID <= 0 {
		t.Fatal("set ZENTROLA_LIVE_CONFIG and a positive ZENTROLA_LIVE_CODEX_RESOURCE_ID")
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	master, err := security.LoadMasterKey(cfg.Security.MasterKey)
	if err != nil {
		t.Fatalf("load master key: %v", err)
	}
	credentials, err := security.NewCredentials(master)
	if err != nil {
		t.Fatalf("init credential cipher: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, cfg.Postgres)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer pool.Close()

	var providerID int64
	var authType, authAdapter string
	var sealed catalog.SealedCredential
	var proxyEnabled bool
	var proxyURL, proxyHeaders catalog.SealedCredential
	var proxyURLVersion, proxyHeadersVersion *int32
	err = pool.QueryRow(ctx, `
		SELECT c.provider_id, c.auth_type, c.auth_adapter,
		       c.credential_ciphertext, c.credential_nonce, c.key_version,
		       p.proxy_enabled, p.proxy_url_ciphertext, p.proxy_url_nonce, p.proxy_url_key_version,
		       p.proxy_headers_ciphertext, p.proxy_headers_nonce, p.proxy_headers_key_version
		FROM provider_credential c JOIN provider p ON p.id=c.provider_id
		WHERE c.id=$1 AND NOT c.is_deleted AND NOT p.is_deleted`, resourceID,
	).Scan(&providerID, &authType, &authAdapter,
		&sealed.Ciphertext, &sealed.Nonce, &sealed.KeyVersion,
		&proxyEnabled, &proxyURL.Ciphertext, &proxyURL.Nonce, &proxyURLVersion,
		&proxyHeaders.Ciphertext, &proxyHeaders.Nonce, &proxyHeadersVersion)
	if err != nil {
		t.Fatalf("read selected credential: %v", err)
	}
	if authType != "SUBSCRIPTION" || authAdapter != openaicodex.AdapterCode {
		t.Fatal("selected credential is not a Codex subscription")
	}
	plain, err := credentials.Decrypt(sealed, catalog.CredentialOwner{ProviderID: providerID, ResourceID: resourceID})
	if err != nil {
		t.Fatalf("decrypt selected credential: %v", err)
	}
	defer clear(plain)
	accessToken, accountID, expiresAt, err := openaicodex.RequestCredential(plain)
	if err != nil {
		t.Fatalf("parse selected credential: %v", err)
	}
	if expiresAt != nil && !expiresAt.After(time.Now().UTC()) {
		t.Fatal("selected access token is expired")
	}

	var outboundProxy *catalog.OutboundProxy
	if proxyEnabled {
		if proxyURLVersion == nil {
			t.Fatal("enabled proxy has no URL")
		}
		proxyURL.KeyVersion = *proxyURLVersion
		urlBytes, err := credentials.DecryptProviderProxy(proxyURL, catalog.ProviderProxyOwner{ProviderID: providerID, Field: "url"})
		if err != nil {
			t.Fatalf("decrypt proxy URL: %v", err)
		}
		outboundProxy = &catalog.OutboundProxy{URL: string(urlBytes)}
		clear(urlBytes)
		if proxyHeadersVersion != nil && *proxyHeadersVersion > 0 {
			proxyHeaders.KeyVersion = *proxyHeadersVersion
			headerBytes, err := credentials.DecryptProviderProxy(proxyHeaders, catalog.ProviderProxyOwner{ProviderID: providerID, Field: "headers"})
			if err != nil {
				t.Fatalf("decrypt proxy headers: %v", err)
			}
			if err := json.Unmarshal(headerBytes, &outboundProxy.Headers); err != nil {
				clear(headerBytes)
				t.Fatal("decode proxy headers")
			}
			clear(headerBytes)
		}
	}
	baseClient := provider.NewUpstreamClient(provider.UpstreamClientOptions{
		NetworkScope: catalog.NetworkScopePublic, DialTimeout: 10 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 20 * time.Second,
		Timeout: 25 * time.Second,
	})
	defer baseClient.CloseIdleConnections()
	client, cleanup, err := provider.ClientWithProxy(ctx, baseClient, outboundProxy, provider.ProxyRequestLog{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("configure HTTP client: %v", err)
	}
	defer cleanup()

	probe := func(name, method, url string, body []byte) {
		t.Run(name, func(t *testing.T) {
			request, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
			if err != nil {
				t.Fatalf("create request: %v", err)
			}
			request.Header.Set("Authorization", "Bearer "+accessToken)
			request.Header.Set("ChatGPT-Account-Id", accountID)
			request.Header.Set("User-Agent", "codex-cli/0.171.0")
			if body != nil {
				request.Header.Set("Content-Type", "application/json")
			}
			response, err := client.Do(request)
			if err != nil {
				t.Fatalf("request failed (%T)", err)
			}
			defer response.Body.Close()
			data, err := io.ReadAll(io.LimitReader(response.Body, 16<<10))
			if err != nil {
				t.Fatalf("read response: %v", err)
			}
			var payload struct {
				Object string     `json:"object"`
				Data   []struct{} `json:"data"`
				Error  struct {
					Code string `json:"code"`
					Type string `json:"type"`
				} `json:"error"`
			}
			_ = json.Unmarshal(data, &payload)
			t.Logf("http_status=%d content_type=%q object=%q data_count=%d error_code=%q error_type=%q",
				response.StatusCode, response.Header.Get("Content-Type"), payload.Object, len(payload.Data),
				safeProbeCode(payload.Error.Code), safeProbeCode(payload.Error.Type))
		})
	}
	probe("credential_control", http.MethodGet, "https://chatgpt.com/backend-api/wham/usage", nil)
	body := []byte(`{"model":"text-embedding-3-large","input":"One short test sentence."}`)
	probe("public_embeddings", http.MethodPost, "https://api.openai.com/v1/embeddings", body)
	probe("codex_backend_embeddings", http.MethodPost, "https://chatgpt.com/backend-api/codex/embeddings", body)
}

func safeProbeCode(value string) string {
	if len(value) > 64 {
		return "unclassified"
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			return "unclassified"
		}
	}
	return value
}
