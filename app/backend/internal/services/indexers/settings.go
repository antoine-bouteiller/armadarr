package indexers

import (
	"encoding/json"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

func encodeIndexer(config core.Config) (*pb.Indexer, error) {
	row := &pb.Indexer{
		Id: config.ID, Name: config.Name, Enabled: config.Enabled,
		LastResort: config.LastResort, Rss: config.RSS, HasPasskey: config.HasPasskey, HasApiKey: config.HasAPIKey,
	}
	if !config.BackoffUntil.IsZero() {
		row.BackoffUntil = timestamppb.New(config.BackoffUntil)
	}

	var settings any
	switch config.Kind {
	case core.EZTV:
		row.Kind = pb.IndexerKind_INDEXER_KIND_EZTV
		value := new(pb.EztvSettings)
		settings = value
		row.Settings = &pb.IndexerSettings{Kind: &pb.IndexerSettings_Eztv{Eztv: value}}
	case core.Knaben:
		row.Kind = pb.IndexerKind_INDEXER_KIND_KNABEN
	case core.LimeTorrents:
		row.Kind = pb.IndexerKind_INDEXER_KIND_LIME_TORRENTS
		value := new(pb.LimeTorrentsSettings)
		settings = value
		row.Settings = &pb.IndexerSettings{Kind: &pb.IndexerSettings_LimeTorrents{LimeTorrents: value}}
	case core.Nyaa:
		row.Kind = pb.IndexerKind_INDEXER_KIND_NYAA
		value := new(pb.NyaaSettings)
		settings = value
		row.Settings = &pb.IndexerSettings{Kind: &pb.IndexerSettings_Nyaa{Nyaa: value}}
	case core.YggReborn:
		row.Kind = pb.IndexerKind_INDEXER_KIND_YGG_REBORN
	case core.Torznab:
		row.Kind = pb.IndexerKind_INDEXER_KIND_TORZNAB
		value := new(pb.TorznabSettings)
		settings = value
		row.Settings = &pb.IndexerSettings{Kind: &pb.IndexerSettings_Torznab{Torznab: value}}
	default:
		return nil, connect.NewError(connect.CodeInternal, "unknown indexer kind")
	}
	if settings != nil && json.Unmarshal(config.Settings, settings) != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not read indexer settings")
	}
	return row, nil
}

func decodeSettings(settings *pb.IndexerSettings) (core.Kind, json.RawMessage, error) {
	switch value := settings.GetKind().(type) {
	case *pb.IndexerSettings_Eztv:
		return marshalSettings(core.EZTV, value.Eztv)
	case *pb.IndexerSettings_LimeTorrents:
		return marshalSettings(core.LimeTorrents, value.LimeTorrents)
	case *pb.IndexerSettings_Nyaa:
		return marshalSettings(core.Nyaa, value.Nyaa)
	case *pb.IndexerSettings_Torznab:
		return marshalSettings(core.Torznab, value.Torznab)
	default:
		return "", nil, rpcerror.New(connect.CodeInvalidArgument, "indexer_settings_kind_required", "an indexer settings kind is required", nil)
	}
}

// The typed settings messages carry only the fields the store accepts, with the same JSON names.
func marshalSettings(kind core.Kind, settings any) (core.Kind, json.RawMessage, error) {
	raw, err := json.Marshal(settings)
	if err != nil {
		return "", nil, connect.NewError(connect.CodeInternal, "could not encode indexer settings")
	}
	return kind, raw, nil
}
