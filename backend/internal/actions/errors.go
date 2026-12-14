package actions

import (
	"errors"
	"net/textproto"
)

type permanentError struct {
	err error
}

func (e *permanentError) Error() string { return e.err.Error() }

func (e *permanentError) Unwrap() error { return e.err }

func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

func IsPermanent(err error) bool {
	var target *permanentError
	return errors.As(err, &target)
}

func retryableStatus(code int) bool {
	return code == 408 || code == 425 || code == 429 || code >= 500
}

func smtpPermanent(err error) error {
	var protoErr *textproto.Error
	if errors.As(err, &protoErr) && protoErr.Code >= 500 {
		return Permanent(err)
	}
	return err
}
