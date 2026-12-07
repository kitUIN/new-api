package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestXznPayRefundProtocolAndAmbiguousResponses(t *testing.T) {
	for _, tc := range []struct {
		name, body       string
		declined, failed bool
	}{
		{"success", `{"code":1,"data":{"trade_no":"P1","out_trade_no":"ORDER1","refund_amount":"0.50","refund_status":"SUCCESS"}}`, false, false},
		{"declined", `{"code":0,"msg":"denied"}`, true, true},
		{"empty", `{}`, false, true},
		{"broken", `{`, false, true},
		{"mismatch", `{"code":1,"data":{"trade_no":"P1","out_trade_no":"ORDER2","refund_amount":"0.50","refund_status":"SUCCESS"}}`, false, true},
		{"wrong amount", `{"code":1,"data":{"trade_no":"P1","out_trade_no":"ORDER1","refund_amount":"5.00","refund_status":"SUCCESS"}}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var client *XznPayClient
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/openapi/pay/refund", r.URL.Path)
				require.Equal(t, http.MethodPost, r.Method)
				require.NoError(t, r.ParseForm())
				params := map[string]string{}
				for k := range r.PostForm {
					params[k] = r.PostForm.Get(k)
				}
				require.True(t, client.VerifyNotify(params))
				require.Equal(t, "0.50", params["refund_amount"])
				require.Equal(t, "ORDER1", params["out_trade_no"])
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			var err error
			client, err = NewXznPayClient(XznPayConfig{GatewayURL: server.URL, PID: "2088001", SignType: "MD5", MD5Key: "secret"}, server.Client())
			require.NoError(t, err)
			declined, err := client.Refund(context.Background(), "ORDER1", 50, "审核通过")
			require.Equal(t, tc.declined, declined)
			require.Equal(t, tc.failed, err != nil)
		})
	}
}
