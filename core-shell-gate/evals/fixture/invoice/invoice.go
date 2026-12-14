// Package invoice decides what state an invoice is in. It is meant to be the
// pure core of billing.
package invoice

import "time"

// Invoice is one bill.
type Invoice struct {
	ID     string
	Amount int64 // in yen
	Due    time.Time
	Paid   bool
}

// Status is where an invoice stands.
type Status int

// The statuses.
const (
	Open Status = iota
	Overdue
	Settled
)

// Classify says where the invoice stands today.
func Classify(inv Invoice) Status {
	if inv.Paid {
		return Settled
	}
	if time.Now().After(inv.Due) {
		return Overdue
	}
	return Open
}

// Notifier sends a reminder.
type Notifier interface {
	Notify(id string) error
}

// Remind sends a reminder for an overdue invoice.
func Remind(inv Invoice, n Notifier) error {
	if Classify(inv) == Overdue {
		return n.Notify(inv.ID)
	}
	return nil
}
