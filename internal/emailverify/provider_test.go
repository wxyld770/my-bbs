package emailverify

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Intercept the signed SDK request before network IO, including responses
// with throttling or server errors that an SDK might otherwise retry.
type mailTransport func(*http.Request) (*http.Response, error)

func (f mailTransport) Call(req *http.Request, _ *http.Transport) (*http.Response, error) {
	return f(req)
}

func TestDirectMailWire(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "test-only")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "test-only")
	for _, status := range []int{200, 403, 429, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			purpose, action := "bind", "绑定邮箱"
			if status == http.StatusOK {
				purpose, action = "recover", "找回野集密码"
			}
			s, err := NewDirectMail("noreply@example.org")
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			s.client.HttpClient = mailTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Host != "dm.ap-southeast-1.aliyuncs.com" || req.URL.Scheme != "https" ||
					strings.Join(req.Header["x-acs-action"], "") != "SingleSendMail" || req.Header.Get("Authorization") == "" {
					t.Fatal("unexpected regional endpoint, action or signature")
				}
				body, err := io.ReadAll(req.Body)
				if err != nil {
					t.Fatal(err)
				}
				fields, err := url.ParseQuery(string(body))
				if err != nil {
					t.Fatal(err)
				}
				if fields.Get("AccountName") != "noreply@example.org" || fields.Get("ToAddress") != "reader@example.org" ||
					fields.Get("AddressType") != "1" || fields.Get("ReplyToAddress") != "false" ||
					!strings.Contains(fields.Get("Subject"), action) || !strings.Contains(fields.Get("TextBody"), action+"验证码是 001234") {
					t.Fatal("wrong sender, recipient or verification message")
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(`{"RequestId":"provider-request","Code":"TestResponse","Message":"internal test detail"}`))}, nil
			})
			id, err := s.Send(t.Context(), "reader@example.org", purpose, "001234")
			if calls != 1 || id != "provider-request" || (err == nil) != (status == 200) ||
				errors.Is(err, ErrRejected) != (status == 403 || status == 429) {
				t.Fatalf("calls=%d, id=%q, error=%v", calls, id, err)
			}
		})
	}
}
