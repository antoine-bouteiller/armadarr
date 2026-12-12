// Package rpcerror builds Connect errors that carry an ErrorDetail, so the client can word them.
package rpcerror

import (
	"errors"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

// New returns an error whose English message serves logs and older clients, and whose reason and
// params let the client word it. Params are raw data, never English sentences.
func New(code connect.Code, reason, message string, params map[string]string) *connect.Error {
	err := connect.NewError(code, message)
	detail, detailErr := connectproto.NewErrorDetail(&pb.ErrorDetail{Reason: reason, Params: params})
	if detailErr != nil {
		return err
	}
	return err.WithDetail(detail)
}

// Detail returns the ErrorDetail err carries, or nil.
func Detail(err error) *pb.ErrorDetail {
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		return nil
	}
	for _, detail := range connectErr.Details() {
		if value, valueErr := connectproto.UnmarshalErrorDetail(detail); valueErr == nil {
			if typed, ok := value.(*pb.ErrorDetail); ok {
				return typed
			}
		}
	}
	return nil
}
