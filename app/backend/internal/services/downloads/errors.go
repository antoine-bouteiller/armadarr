package downloads

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
)

func rpcError(err error) error {
	// An upstream timeout is a client failure, not the RPC's own deadline.
	var clientErr *downloadclients.Error
	if errors.As(err, &clientErr) {
		if clientErr.Reason == downloadclients.Rejected {
			return connect.NewError(connect.CodeInvalidArgument, clientErr.Error())
		}
		return connect.NewError(connect.CodeUnavailable, clientErr.Error())
	}
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded.Error())
	case errors.Is(err, downloadclients.ErrClientNotFound):
		return connect.NewError(connect.CodeNotFound, downloadclients.ErrClientNotFound.Error())
	case errors.Is(err, downloadclients.ErrNameTaken):
		return connect.NewError(connect.CodeAlreadyExists, downloadclients.ErrNameTaken.Error())
	case errors.Is(err, downloadclients.ErrKindChanged):
		return connect.NewError(connect.CodeInvalidArgument, downloadclients.ErrKindChanged.Error())
	case errors.Is(err, downloadclients.ErrInvalidItemID):
		return connect.NewError(connect.CodeInvalidArgument, downloadclients.ErrInvalidItemID.Error())
	case errors.Is(err, downloadclients.ErrInvalidAddition):
		return connect.NewError(connect.CodeInvalidArgument, downloadclients.ErrInvalidAddition.Error())
	case errors.Is(err, downloadclients.ErrClientDisabled):
		return connect.NewError(connect.CodeUnavailable, downloadclients.ErrClientDisabled.Error())
	case errors.Is(err, downloadclients.ErrClientUnavailable):
		return connect.NewError(connect.CodeUnavailable, downloadclients.ErrClientUnavailable.Error())
	case errors.Is(err, downloadclients.ErrSessionChanged):
		return connect.NewError(connect.CodeFailedPrecondition, downloadclients.ErrSessionChanged.Error())
	}
	// Unexpected store errors can contain SQL, connection settings, or credential data.
	return connect.NewError(connect.CodeInternal, "download service failed")
}
