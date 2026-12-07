package controller

import "strings"

func isWalletWeChatPayment(values ...string) bool {
	for _, value := range values {
		value = strings.ToLower(value)
		for _, token := range []string{"wxpay", "wechat", "weixin", "微信"} {
			if strings.Contains(value, token) {
				return true
			}
		}
	}
	return false
}
