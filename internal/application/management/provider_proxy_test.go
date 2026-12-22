package management

import (
	"context"
	"errors"
	"reflect"
	"testing"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/catalog"
)

func TestApplyProviderProxyResolvesMaskedCredentials(t *testing.T) {
	tests := []struct {
		name, stored, input, want string
		invalid                   bool
	}{
		{name: "地址未改动", stored: "http://user:pass@p.example.com:80", input: "http://******:******@p.example.com:80", want: "http://user:pass@p.example.com:80"},
		{name: "只改协议和地址", stored: "http://user:pass@p.example.com:80", input: "socks5://******:******@q.example.com:1080", want: "socks5://user:pass@q.example.com:1080"},
		{name: "只改密码", stored: "http://user:pass@p.example.com:80", input: "http://******:new@p.example.com:80", want: "http://user:new@p.example.com:80"},
		{name: "只改用户名", stored: "http://user:pass@p.example.com:80", input: "http://new:******@p.example.com:80", want: "http://new:pass@p.example.com:80"},
		{name: "全部更新", stored: "http://user:pass@p.example.com:80", input: "http://new:secret@p.example.com:80", want: "http://new:secret@p.example.com:80"},
		{name: "删除凭据改为无认证", stored: "http://user:pass@p.example.com:80", input: "http://p.example.com:80", want: "http://p.example.com:80"},
		{name: "删除密码只留用户名", stored: "http://user:pass@p.example.com:80", input: "http://******@p.example.com:80", want: "http://user@p.example.com:80"},
		{name: "原值含转义字符", stored: "http://us%40er:p%3Ass@p.example.com:80", input: "http://******:******@q.example.com:80", want: "http://us%40er:p%3Ass@q.example.com:80"},
		{name: "原来没有凭据", stored: "http://p.example.com:80", input: "http://******:******@p.example.com:80", invalid: true},
		{name: "原来没有密码", stored: "http://user@p.example.com:80", input: "http://******:******@p.example.com:80", invalid: true},
		{name: "新增时不能使用掩码", input: "http://******:******@p.example.com:80", invalid: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &ProviderService{cipher: providerTestCipher{}}
			current := Provider{ID: 81}
			if test.stored != "" {
				var err error
				if current, err = service.applyProviderProxy(current, ProviderInput{ProxyEnabled: true, ProxyURL: test.stored}); err != nil {
					t.Fatal(err)
				}
			}
			updated, err := service.applyProviderProxy(current, ProviderInput{ProxyEnabled: true, ProxyURL: test.input})
			if test.invalid {
				if !errors.Is(err, errInvalidProviderProxy) {
					t.Fatalf("unresolvable mask accepted: %q, %v", updated.ProxyURLSealed.Ciphertext, err)
				}
				return
			}
			if err != nil || string(updated.ProxyURLSealed.Ciphertext) != test.want {
				t.Fatalf("stored proxy = %q, %v; want %q", updated.ProxyURLSealed.Ciphertext, err, test.want)
			}
		})
	}
}

type proxyTesterFunc func(ProxyTestTarget, *catalog.OutboundProxy) ProxyTestResult

func (f proxyTesterFunc) TestProxy(_ context.Context, target ProxyTestTarget, proxy *catalog.OutboundProxy) ProxyTestResult {
	return f(target, proxy)
}

type brokenProxyCipher struct{ providerTestCipher }

func (brokenProxyCipher) DecryptProviderProxy(catalog.SealedCredential, catalog.ProviderProxyOwner) ([]byte, error) {
	return nil, errors.New("wrong key")
}

func TestTestProviderProxy(t *testing.T) {
	stored := Provider{
		ID: 81, ProxyEnabled: true,
		ProxyURLSealed:     catalog.SealedCredential{Ciphertext: []byte("http://user:pass@p.example.com:80"), KeyVersion: 1},
		ProxyHeadersSealed: catalog.SealedCredential{Ciphertext: []byte(`{"X-Token":"secret"}`), KeyVersion: 1},
	}
	const endpoint = "https://api.example.com/v1"
	tests := []struct {
		name     string
		input    ProviderProxyTestInput
		cipher   Cipher
		want     *catalog.OutboundProxy
		wantCode string
		wantErr  error
	}{
		{
			name: "沿用已保存的凭据与 Header",
			input: ProviderProxyTestInput{ProviderID: 81, TargetURL: endpoint + "/", ProxyURL: "http://******:******@q.example.com:81",
				ProxyHeaders: []ProviderProxyHeaderInput{{Key: "x-token"}}},
			want: &catalog.OutboundProxy{URL: "http://user:pass@q.example.com:81", Headers: map[string]string{"X-Token": "secret"}}, wantCode: "OK",
		},
		{
			name:  "新增服务商使用提交的凭据",
			input: ProviderProxyTestInput{TargetURL: endpoint, ProxyURL: "socks5://a:b@q.example.com:81"},
			want:  &catalog.OutboundProxy{URL: "socks5://a:b@q.example.com:81", Headers: map[string]string{}}, wantCode: "OK",
		},
		{name: "新增服务商不能使用掩码", input: ProviderProxyTestInput{TargetURL: endpoint, ProxyURL: "http://******:******@q.example.com:81"}, wantErr: appsec.ErrInvalidArgument},
		{name: "缺少接口地址", input: ProviderProxyTestInput{ProxyURL: "http://q.example.com:81"}, wantErr: appsec.ErrInvalidArgument},
		{name: "公网范围拒绝内网地址", input: ProviderProxyTestInput{TargetURL: "https://10.0.0.1", ProxyURL: "http://q.example.com:81"}, wantErr: appsec.ErrInvalidArgument},
		{
			name: "已保存的凭据无法解密", cipher: brokenProxyCipher{},
			input:    ProviderProxyTestInput{ProviderID: 81, TargetURL: endpoint, ProxyURL: "http://******:******@q.example.com:81"},
			wantCode: "PROXY_CONFIGURATION_UNRECOVERABLE",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var got *catalog.OutboundProxy
			tester := proxyTesterFunc(func(target ProxyTestTarget, proxy *catalog.OutboundProxy) ProxyTestResult {
				if target.TargetURL != endpoint || target.NetworkScope != catalog.NetworkScopePublic {
					t.Fatalf("unexpected target: %+v", target)
				}
				got = proxy
				return ProxyTestResult{OK: true, Code: "OK"}
			})
			cipher := test.cipher
			if cipher == nil {
				cipher = providerTestCipher{}
			}
			service := New(resourceTestStore{writer: &resourceTestWriter{provider: stored}}, nil, cipher, nil, WithProxyTester(tester))
			result, err := service.TestProviderProxy(context.Background(), admin.Identity{ID: 1}, test.input)
			if !errors.Is(err, test.wantErr) || result.Code != test.wantCode {
				t.Fatalf("result = %+v, %v; want code %q, error %v", result, err, test.wantCode, test.wantErr)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("proxy = %+v; want %+v", got, test.want)
			}
		})
	}
	service := New(resourceTestStore{writer: &resourceTestWriter{provider: stored}}, nil, providerTestCipher{}, nil)
	if _, err := service.TestProviderProxy(context.Background(), admin.Identity{ID: 1}, ProviderProxyTestInput{
		TargetURL: endpoint, ProxyURL: "http://q.example.com:81",
	}); !errors.Is(err, appsec.ErrUnavailable) {
		t.Fatalf("missing tester error = %v", err)
	}
}
