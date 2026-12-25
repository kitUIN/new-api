// Package billing defines funding decisions shared by request and task ledgers.
package billing

const (
	Wallet       = "wallet"
	Subscription = "subscription"
)

// Sources returns the ordered funding choices. Only insufficient credit
// permits trying another source. Storage failures must abort the operation.
func Sources(preference string) []string {
	switch preference {
	case "wallet_only":
		return []string{Wallet}
	case "subscription_only":
		return []string{Subscription}
	case "wallet_first":
		return []string{Wallet, Subscription}
	default:
		return []string{Subscription, Wallet}
	}
}
