// Package bus implements the shared payment contract and reliable delivery.
package bus

const (
	Requested = "payment.requested"
	Completed = "payment.completed"

	Finished  = "FINISHED"
	Cancelled = "CANCELLED"

	NoAccount = "NO_ACCOUNT"
	NoFunds   = "INSUFFICIENT_FUNDS"
)

type Request struct {
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
	Amount  int64  `json:"amount"`
}

type Result struct {
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
}
