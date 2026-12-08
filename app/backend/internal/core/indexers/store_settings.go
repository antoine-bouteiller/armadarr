package indexers

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

type mirrorStoreSettings struct {
	URL string `json:"url,omitempty"`
}

type nyaaStoreSettings struct {
	URL      string `json:"url,omitempty"`
	Category string `json:"category,omitempty"`
	Filter   int    `json:"filter,omitempty"`
}

type torznabStoreSettings struct {
	URL              string  `json:"url"`
	MovieCategories  []int32 `json:"movie_categories,omitempty"`
	SeriesCategories []int32 `json:"series_categories,omitempty"`
	UseByparr        bool    `json:"use_byparr,omitempty"`
}

func validateStoreSettings(kind Kind, raw json.RawMessage) (json.RawMessage, error) {
	var settings any
	switch kind {
	case EZTV, LimeTorrents:
		settings = new(mirrorStoreSettings)
	case Nyaa:
		settings = new(nyaaStoreSettings)
	case Torznab:
		settings = new(torznabStoreSettings)
	default:
		settings = new(struct{})
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) || !json.Valid(raw) || decoder.Decode(settings) != nil {
		return nil, fmt.Errorf("%w: settings do not match indexer kind", ErrInvalid)
	}
	switch decoded := settings.(type) {
	case *mirrorStoreSettings:
		if err := validateStoreURL(decoded.URL, false); err != nil {
			return nil, err
		}
	case *nyaaStoreSettings:
		if err := validateStoreURL(decoded.URL, false); err != nil {
			return nil, err
		}
		if !validNyaaCategory(decoded.Category) || decoded.Filter < 0 || decoded.Filter > 2 {
			return nil, fmt.Errorf("%w: invalid Nyaa.si category or filter", ErrInvalid)
		}
	case *torznabStoreSettings:
		if err := validateStoreURL(decoded.URL, true); err != nil {
			return nil, err
		}
		for _, categories := range [][]int32{decoded.MovieCategories, decoded.SeriesCategories} {
			for _, id := range categories {
				if id <= 0 {
					return nil, fmt.Errorf("%w: Torznab category IDs must be positive", ErrInvalid)
				}
			}
		}
	}
	// Persist only the decoded fields. In particular, an earlier duplicate URL field cannot
	// survive in the stored JSON after a safe final URL value passes validation.
	return json.Marshal(settings)
}

func validateStoreURL(raw string, required bool) error {
	if raw == "" && !required {
		return nil
	}
	if _, err := indexerhttp.URL(raw); err != nil {
		return fmt.Errorf("%w: URL must be absolute HTTP or HTTPS without embedded credentials", ErrInvalid)
	}
	return nil
}

func validNyaaCategory(category string) bool {
	if category == "" || category == "0_0" {
		return true
	}
	// The last subcategory for Anime, Audio, Literature, Live action, Pictures and Software.
	const maxima = "423422"
	return len(category) == 3 && category[0] >= '1' && category[0] <= '6' && category[1] == '_' &&
		category[2] >= '0' && category[2] <= maxima[category[0]-'1']
}
