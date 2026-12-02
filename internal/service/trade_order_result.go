package service

import (
	"errors"
	"strings"
)

// ErrOrderPlacementUncertain means the server returned no order ID, so the
// caller cannot conclude whether the order was placed.
var ErrOrderPlacementUncertain = errors.New("order placement result is unknown: the server returned no order ID; the order may not have been placed; check current and historical orders before retrying")

// ValidatePlacedOrderID checks that a successful order response includes an ID.
func ValidatePlacedOrderID(orderID string) error {
	if len(strings.TrimSpace(orderID)) == 0 {
		return ErrOrderPlacementUncertain
	}
	return nil
}
