// Package apperr defines business errors that carry a stable machine-readable
// code and the HTTP status the API should answer with.
package apperr

import (
	"errors"
	"net/http"
)

type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func New(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

// Is lets errors.Is match on the code, so wrapped copies still compare equal.
func (e *Error) Is(target error) bool {
	var t *Error
	return errors.As(target, &t) && t.Code == e.Code
}

var (
	ErrSlotFull            = New(http.StatusConflict, "SLOT_FULL", "this pickup slot is already full")
	ErrSlotClosed          = New(http.StatusUnprocessableEntity, "SLOT_CLOSED", "ordering for this pickup slot has closed")
	ErrOutOfStock          = New(http.StatusConflict, "OUT_OF_STOCK", "not enough pre-order stock left for an item")
	ErrItemUnavailable     = New(http.StatusConflict, "ITEM_UNAVAILABLE", "pre-order for an item is closed")
	ErrIdempotencyConflict = New(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "this Idempotency-Key was already used with a different request")
	ErrVendorClosed        = New(http.StatusConflict, "VENDOR_CLOSED", "this vendor is not taking pre-orders right now")
	ErrInvalidTransition   = New(http.StatusConflict, "INVALID_STATUS_TRANSITION", "the order cannot move to that status from its current status")
	ErrInvalidPickupCode   = New(http.StatusNotFound, "INVALID_PICKUP_CODE", "no ready order matches this pickup code")
	ErrAmbiguousShortCode  = New(http.StatusConflict, "AMBIGUOUS_SHORT_CODE", "more than one order matches; scan the QR code instead")
	ErrNotFound            = New(http.StatusNotFound, "NOT_FOUND", "resource not found")
	ErrForbidden           = New(http.StatusForbidden, "FORBIDDEN", "you are not allowed to do this")
	ErrUnauthorized        = New(http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid access token")
	ErrInvalidCredentials  = New(http.StatusUnauthorized, "INVALID_CREDENTIALS", "wrong email or password")
	ErrEmailTaken          = New(http.StatusConflict, "EMAIL_TAKEN", "an account with this email already exists")
	ErrRateLimited         = New(http.StatusTooManyRequests, "RATE_LIMITED", "too many requests, slow down")
	ErrCapacityBelowBooked = New(http.StatusConflict, "CAPACITY_BELOW_BOOKED", "capacity cannot be lower than the number of orders already booked")
	ErrMenuItemInUse       = New(http.StatusConflict, "MENU_ITEM_IN_USE", "this item already has orders; close its pre-order instead of deleting it")
)

// Validation returns a 400 error with a custom message.
func Validation(msg string) *Error {
	return New(http.StatusBadRequest, "VALIDATION_ERROR", msg)
}
