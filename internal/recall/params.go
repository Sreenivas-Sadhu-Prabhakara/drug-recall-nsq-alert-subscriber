package recall

// Params holds the few numbers the operator may set. There is deliberately no
// statutory rate, threshold or deadline hard-coded anywhere in this tool: a
// recall either names your stock or it does not, and that is not a matter of any
// figure that could drift. The one parameter is a reminder about freshness,
// which is the tool's own convention and labelled as such.
type Params struct {
	// StaleDays is how old the newest imported list may be before the tool warns
	// that newer lists probably exist. CDSCO publishes monthly, so the default of
	// 45 days means "you are missing at least one month". It is the tool's own
	// rule of thumb, not a regulator's deadline.
	StaleDays int `json:"staleDays"`
}

// DefaultParams is the starting convention.
func DefaultParams() Params { return Params{StaleDays: 45} }

// OrDefault repairs a parameter block loaded from a file that predates a field
// or holds a nonsensical value, without silently accepting zero as a choice.
func (p Params) OrDefault() Params {
	if p.StaleDays <= 0 {
		p.StaleDays = DefaultParams().StaleDays
	}
	return p
}
