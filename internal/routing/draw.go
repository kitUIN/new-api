// Package routing contains read-only candidate selection rules.
package routing

type Choice struct{ ID, Weight int }
type Draw struct {
	Choice
	Reason string
	Total  int
}

// Pick receives one non-empty priority pool. Zero weights participate in
// uniform selection only when all candidates have zero weight.
func Pick(pool []Choice, intn func(int) int) Draw {
	if len(pool) == 1 {
		return Draw{Choice: pool[0], Reason: "priority"}
	}
	total := 0
	for _, c := range pool {
		total += c.Weight
	}
	if total == 0 {
		return Draw{Choice: pool[intn(len(pool))], Reason: "uniform"}
	}
	ticket := intn(total)
	for _, c := range pool {
		ticket -= c.Weight
		if ticket < 0 {
			return Draw{Choice: c, Reason: "weighted", Total: total}
		}
	}
	panic("invalid routing draw")
}
