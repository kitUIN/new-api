package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/shopspring/decimal"
)

type XznPayRefundResponse struct {
	Code *int   `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		TradeNo      string `json:"trade_no"`
		OutTradeNo   string `json:"out_trade_no"`
		RefundAmount string `json:"refund_amount"`
		RefundStatus string `json:"refund_status"`
	} `json:"data"`
}

// The boolean is true only when the provider explicitly declined the request.
// Transport errors and malformed responses have an unknown outcome.
func (client *XznPayClient) Refund(ctx context.Context, order string, cents int64, reason string) (bool, error) {
	params := map[string]string{
		"pid": client.config.PID, "out_trade_no": order,
		"refund_amount": decimal.NewFromInt(cents).Shift(-2).StringFixed(2),
		"refund_reason": reason, "timestamp": fmt.Sprint(time.Now().Unix()), "sign_type": client.config.SignType,
	}
	sign, err := client.sign(params)
	if err != nil {
		return true, err
	} // no request sent
	params["sign"] = sign
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	ctx, cancel := context.WithTimeout(ctx, xznPayRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, client.config.GatewayURL+"/openapi/pay/refund", strings.NewReader(form.Encode()))
	if err != nil {
		return true, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// Redirects must never replay a money-moving POST to another endpoint.
	httpClient := *client.httpClient
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, xznPayMaxResponseBytes+1))
	if err != nil {
		return false, err
	}
	if response.StatusCode != http.StatusOK || len(body) > xznPayMaxResponseBytes {
		return false, errors.New("XznPay 退款响应异常，请核对平台订单")
	}
	var result XznPayRefundResponse
	if err := common.Unmarshal(body, &result); err != nil {
		return false, err
	}
	if result.Code != nil && *result.Code == 0 {
		return true, fmt.Errorf("XznPay 退款失败：%s", result.Msg)
	}
	amount, err := decimal.NewFromString(result.Data.RefundAmount)
	if result.Code == nil || *result.Code != 1 || result.Data.OutTradeNo != order || result.Data.TradeNo == "" || result.Data.RefundStatus != "SUCCESS" || err != nil || !amount.Equal(decimal.NewFromInt(cents).Shift(-2)) {
		return false, errors.New("XznPay 退款结果无法确认，请核对平台订单")
	}
	return false, nil
}

func ApproveWalletRefund(ctx context.Context, client *XznPayClient, id, reviewer int, reason string) error {
	refund, err := model.ReviewWalletRefund(id, reviewer, true, reason)
	if err != nil {
		return err
	}
	declined, payErr := client.Refund(context.WithoutCancel(ctx), refund.OriginalTradeNo, refund.AmountCents, reason)
	status, message := model.RefundSuccess, ""
	if payErr != nil {
		status, message = model.RefundUnknown, payErr.Error()
		if declined {
			status = model.RefundFailed
		}
	}
	if err := model.FinishWalletRefund(id, status, message); err != nil {
		return fmt.Errorf("退款结果保存失败，请在订单历史中核对：%w", err)
	}
	if payErr != nil {
		return fmt.Errorf("退款余额继续冻结，请查看订单历史：%w", payErr)
	}
	return nil
}
