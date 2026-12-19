package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"sublink/config"
	"sublink/middlewares"
	"sublink/models"
)

func TestReadableClashYAMLUnescapesEmojiInDoubleQuotesOnly(t *testing.T) {
	raw := "" +
		"# comment keeps literal \\U0001F1ED\\U0001F1F0\n" +
		"proxies:\n" +
		"  - name: \"\\U0001F1ED\\U0001F1F0 香港 01 \\U0001F680\"\n" +
		"    single: '\\U0001F1ED\\U0001F1F0'\n" +
		"    escaped: \"\\\\U0001F1ED\\\\U0001F1F0\"\n"
	got := readableClashYAML([]byte(raw))
	if !strings.Contains(got, `name: "🇭🇰 香港 01 🚀"`) {
		t.Fatalf("double-quoted emoji was not unescaped:\n%s", got)
	}
	if !strings.Contains(got, `# comment keeps literal \U0001F1ED\U0001F1F0`) {
		t.Fatalf("comment literal \\U was altered:\n%s", got)
	}
	if !strings.Contains(got, `single: '\U0001F1ED\U0001F1F0'`) {
		t.Fatalf("single-quoted literal \\U was altered:\n%s", got)
	}
	if !strings.Contains(got, `escaped: "\\U0001F1ED\\U0001F1F0"`) {
		t.Fatalf("escaped backslash sequence was altered:\n%s", got)
	}
}

func TestGetClientSupportsPlainURISubscriptionAndEmojiClash(t *testing.T) {
	setupClientsAPITestDB(t)
	clashTemplatePath := writeTestClashTemplate(t)
	surgeTemplatePath := writeTestSurgeTemplate(t)
	createClientSubscriptionFixture(t, clashTemplatePath, surgeTemplatePath, "emoji-sub", "emoji-token", "🇭🇰 香港节点 🚀")

	// 1. Clash 输出应直接显示国旗与表情，而非 \U 转义
	clashRec := performClientRequest(t, http.MethodGet, "/c/?token=emoji-token&client=clash")
	if clashRec.Code != http.StatusOK {
		t.Fatalf("clash status = %d, body = %s", clashRec.Code, clashRec.Body.String())
	}
	clashBody := clashRec.Body.String()
	if !strings.Contains(clashBody, "🇭🇰 香港节点 🚀") || strings.Contains(clashBody, `\U0001F1ED`) {
		t.Fatalf("clash output did not render readable emoji:\n%s", clashBody)
	}

	// 2. 纯文本 URI 输出不进行 Base64 编码，且设置 text/plain
	uriRec := performClientRequest(t, http.MethodGet, "/c/?token=emoji-token&client=uri")
	if uriRec.Code != http.StatusOK {
		t.Fatalf("uri status = %d, body = %s", uriRec.Code, uriRec.Body.String())
	}
	if ct := uriRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("uri Content-Type = %q, want text/plain", ct)
	}
	uriBody := strings.TrimSpace(uriRec.Body.String())
	if !strings.HasPrefix(uriBody, "ss://") {
		t.Fatalf("uri body should be plain URI line, got %q", uriBody)
	}
}

func TestGetTokenUsesConfiguredExpireDays(t *testing.T) {
	t.Setenv("SUBLINK_JWT_SECRET", "tier1-test-jwt-secret-key-123456")
	t.Setenv("SUBLINK_EXPIRE_DAYS", "30")
	config.LoadBootstrap()

	user := &models.User{Username: "tester", Password: "hashed-password"}
	tokenStr, err := GetToken(user)
	if err != nil {
		t.Fatalf("GetToken failed: %v", err)
	}
	claims, err := middlewares.ParseToken(tokenStr)
	if err != nil {
		t.Fatalf("ParseToken failed: %v", err)
	}
	duration := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time)
	if duration < 29*24*time.Hour || duration > 31*24*time.Hour {
		t.Fatalf("token lifetime = %v, want ~30 days", duration)
	}
}

func TestGenerateSurgeProxyGroupsPreservesRegexParenthesesAndRebasesRefs(t *testing.T) {
	acl := "" +
		"custom_proxy_group=HK`url-test`(香港|HK)`http://www.gstatic.com/generate_204`300,,50\n" +
		"custom_proxy_group=Multi`select`(香港|HK)`((US|美国)\\1)`[]DIRECT\n"
	_, groups := parseACLConfig(acl, "surge")
	out := generateSurgeProxyGroups(groups, false)
	if !strings.Contains(out, "policy-regex-filter=(香港|HK)") {
		t.Fatalf("single Surge regex filter lost parentheses:\n%s", out)
	}
	if !strings.Contains(out, `policy-regex-filter=(?:(香港|HK))|(?:((US|美国)\2))`) {
		t.Fatalf("merged Surge regex filter did not preserve groups or rebase backref:\n%s", out)
	}

	rebased, captures := rebaseSurgeBackreferences(`(a)(b)\10`, 1)
	if captures != 2 {
		t.Fatalf("captures = %d, want 2", captures)
	}
	if rebased != `(a)(b)\20` {
		t.Fatalf("rebased = %q, want %q (must not swallow literal '0' when next > captures)", rebased, `(a)(b)\20`)
	}
}
