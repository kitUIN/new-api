package common

import "github.com/QuantumNous/new-api/pkg/money"

func GetTrustQuota() money.USD {
	return 10 * money.Dollar
}
