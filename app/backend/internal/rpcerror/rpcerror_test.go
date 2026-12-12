package rpcerror

import (
	"testing"

	"connectrpc.com/connect/v2"
)

func TestNewCarriesReasonAndParams(t *testing.T) {
	err := New(connect.CodeAlreadyExists, "indexer_name_taken", "indexer name is taken", map[string]string{"name": "Knaben"})
	detail := Detail(err)
	if detail.GetReason() != "indexer_name_taken" || detail.GetParams()["name"] != "Knaben" {
		t.Fatalf("detail = %v", detail)
	}
	if err.Message() != "indexer name is taken" {
		t.Fatalf("message = %q", err.Message())
	}
}
