package downloads

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

func rpcError(err error) error {
	// An upstream timeout is a client failure, not the RPC's own deadline.
	var clientErr *downloadclients.Error
	if errors.As(err, &clientErr) {
		if clientErr.Reason == downloadclients.Rejected {
			return rpcerror.New(connect.CodeInvalidArgument, "download_client_request_rejected", clientErr.Error(), map[string]string{"error": clientErr.Err.Error()})
		}
		return rpcerror.New(connect.CodeUnavailable, "download_client_request_failed", clientErr.Error(), map[string]string{"error": clientErr.Err.Error()})
	}
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded.Error())
	case errors.Is(err, downloadclients.ErrClientNotFound):
		return rpcerror.New(connect.CodeNotFound, "download_client_not_found", downloadclients.ErrClientNotFound.Error(), nil)
	case errors.Is(err, downloadclients.ErrKindChanged):
		return rpcerror.New(connect.CodeInvalidArgument, "download_client_kind_changed", downloadclients.ErrKindChanged.Error(), nil)
	case errors.Is(err, downloadclients.ErrInvalidItemID):
		return rpcerror.New(connect.CodeInvalidArgument, "download_item_id_invalid", downloadclients.ErrInvalidItemID.Error(), nil)
	case errors.Is(err, downloadclients.ErrInvalidAddition):
		return rpcerror.New(connect.CodeInvalidArgument, "download_source_invalid", downloadclients.ErrInvalidAddition.Error(), nil)
	case errors.Is(err, downloadclients.ErrClientDisabled):
		return rpcerror.New(connect.CodeUnavailable, "download_client_disabled", downloadclients.ErrClientDisabled.Error(), nil)
	case errors.Is(err, downloadclients.ErrClientUnavailable):
		return rpcerror.New(connect.CodeUnavailable, "download_client_unavailable", downloadclients.ErrClientUnavailable.Error(), nil)
	case errors.Is(err, downloadclients.ErrSessionChanged):
		return rpcerror.New(connect.CodeFailedPrecondition, "download_session_changed", downloadclients.ErrSessionChanged.Error(), nil)
	}
	// Unexpected store errors can contain SQL, connection settings, or credential data.
	return connect.NewError(connect.CodeInternal, "download service failed")
}

func clientMutationError(err error, name string) error {
	if errors.Is(err, downloadclients.ErrNameTaken) {
		return rpcerror.New(connect.CodeAlreadyExists, "download_client_name_taken", downloadclients.ErrNameTaken.Error(), map[string]string{"name": name})
	}
	return rpcError(err)
}
