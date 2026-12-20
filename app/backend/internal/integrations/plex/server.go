package plex

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Section is a library directory and its reported scan state.
type Section struct {
	Key        string     `json:"key"`
	Type       string     `json:"type"`
	Refreshing bool       `json:"refreshing"`
	Locations  []Location `json:"Location"`
}

// Location is a folder registered with a library section.
type Location struct {
	Path string `json:"path"`
}

// Item is a Plex metadata item, with any GUIDs, preferences, and media the endpoint includes.
type Item struct {
	RatingKey   string       `json:"ratingKey"`
	GUIDs       []GUID       `json:"Guid"`
	Preferences []Preference `json:"-"`
	Media       []Media      `json:"Media"`
}

// UnmarshalJSON unwraps the item's nested Preferences.Setting list.
func (item *Item) UnmarshalJSON(data []byte) error {
	type itemFields Item
	wire := struct {
		*itemFields
		// Plex's own "guid" string would otherwise fold onto the "Guid" list.
		PlexGUID    json.RawMessage `json:"guid"`
		Preferences struct {
			Settings []Preference `json:"Setting"`
		} `json:"Preferences"`
	}{itemFields: (*itemFields)(item)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	item.Preferences = wire.Preferences.Settings
	return nil
}

// LanguageOverride is empty when Plex uses the section's language.
func (item Item) LanguageOverride() string {
	for _, setting := range item.Preferences {
		if setting.ID == "languageOverride" {
			return setting.Value
		}
	}
	return ""
}

// GUID identifies an item with a Plex or external metadata agent.
type GUID struct {
	ID string `json:"id"`
}

// Preference is a setting and its current value, expressed as text.
type Preference struct {
	ID    string
	Value string
}

// UnmarshalJSON accepts the string, number, and boolean setting values returned by Plex.
func (p *Preference) UnmarshalJSON(data []byte) error {
	var wire struct {
		ID    string          `json:"id"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*p = Preference{ID: wire.ID}
	if len(wire.Value) == 0 || string(wire.Value) == "null" {
		return nil
	}
	if wire.Value[0] == '"' {
		return json.Unmarshal(wire.Value, &p.Value)
	}
	// Other settings can have numeric or boolean values.
	if wire.Value[0] == '{' || wire.Value[0] == '[' {
		return fmt.Errorf("invalid preference value")
	}
	p.Value = string(wire.Value)
	return nil
}

// Media is a version of an item made up of one or more parts.
type Media struct {
	Parts []Part `json:"Part"`
}

// Part is one file and any streams Plex included for it.
type Part struct {
	ID      string   `json:"id"`
	File    string   `json:"file"`
	Streams []Stream `json:"Stream"`
}

// UnmarshalJSON reads numeric or quoted part IDs without losing precision.
func (part *Part) UnmarshalJSON(data []byte) error {
	type partFields Part
	wire := struct {
		*partFields
		ID textID `json:"id"`
	}{partFields: (*partFields)(part)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	part.ID = string(wire.ID)
	return nil
}

// Stream is one track in a part, with the selection state Plex reports for the caller.
type Stream struct {
	ID           string `json:"id"`
	LanguageCode string `json:"languageCode"`
	StreamType   int    `json:"streamType"`
	Forced       bool   `json:"forced"`
	Selected     bool   `json:"selected"`
}

// UnmarshalJSON reads numeric or quoted stream IDs without losing precision.
func (stream *Stream) UnmarshalJSON(data []byte) error {
	type streamFields Stream
	wire := struct {
		*streamFields
		ID textID `json:"id"`
	}{streamFields: (*streamFields)(stream)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	stream.ID = string(wire.ID)
	return nil
}

// Part and stream IDs can be numbers on the wire; their text form is used in requests.
type textID string

func (id *textID) UnmarshalJSON(data []byte) error {
	if data[0] == '"' || string(data) == "null" {
		return json.Unmarshal(data, (*string)(id))
	}
	if _, err := strconv.ParseInt(string(data), 10, 64); err != nil {
		return err
	}
	*id = textID(data)
	return nil
}

// ListSections reads the library sections accessible with the server token.
func (c *Client) ListSections(ctx context.Context, clientID, serverToken string) ([]Section, error) {
	type sectionContainer struct {
		Sections []Section `json:"Directory"`
	}
	out, err := readContainer[sectionContainer](ctx, c, "list sections", "/library/sections", clientID, serverToken, nil)
	return out.Sections, err
}

// ScanFolder requests a scan of one folder in the specified section.
func (c *Client) ScanFolder(ctx context.Context, clientID, serverToken, sectionID, folder string) error {
	return c.command(ctx, "scan folder", http.MethodGet, sectionPath(sectionID)+"/refresh", clientID, serverToken, url.Values{"path": {folder}})
}

// ReadItem reads a metadata item with its preferences, using the server token.
func (c *Client) ReadItem(ctx context.Context, clientID, serverToken, ratingKey string) (Item, error) {
	return c.readItem(ctx, "read item preferences", clientID, serverToken, ratingKey, url.Values{"includePreferences": {"1"}})
}

// SetLanguageOverride writes the item's override; an empty value restores the section default.
func (c *Client) SetLanguageOverride(ctx context.Context, clientID, serverToken, ratingKey, override string) error {
	return c.command(ctx, "set language override", http.MethodPut, itemPath(ratingKey)+"/prefs", clientID, serverToken, url.Values{"languageOverride": {override}})
}

// RefreshItem asks Plex to fetch the item's metadata again.
func (c *Client) RefreshItem(ctx context.Context, clientID, serverToken, ratingKey string) error {
	return c.command(ctx, "refresh item", http.MethodPut, itemPath(ratingKey)+"/refresh", clientID, serverToken, nil)
}

// ListEpisodes lists a show's episodes and parts. Plex may not include the streams here.
func (c *Client) ListEpisodes(ctx context.Context, clientID, serverToken, ratingKey string) ([]Item, error) {
	out, err := readContainer[itemContainer](ctx, c, "list episodes", itemPath(ratingKey)+"/allLeaves", clientID, serverToken, nil)
	return out.Items, err
}

// ReadStreams reads an item's media and stream choices with the caller's user token.
func (c *Client) ReadStreams(ctx context.Context, clientID, userToken, ratingKey string) (Item, error) {
	return c.readItem(ctx, "read streams", clientID, userToken, ratingKey, nil)
}

// SetStreams changes selections for one part. An empty ID leaves that selection
// untouched; subtitleStreamID "0" selects no subtitle.
func (c *Client) SetStreams(ctx context.Context, clientID, userToken, partID, audioStreamID, subtitleStreamID string) error {
	query := url.Values{}
	if audioStreamID != "" {
		query.Set("audioStreamID", audioStreamID)
	}
	if subtitleStreamID != "" {
		query.Set("subtitleStreamID", subtitleStreamID)
	}
	return c.command(ctx, "set streams", http.MethodPut, "/library/parts/"+url.PathEscape(partID), clientID, userToken, query)
}

type itemContainer struct {
	Items []Item `json:"Metadata"`
}

func (c *Client) readItem(ctx context.Context, operation, clientID, token, ratingKey string, query url.Values) (Item, error) {
	out, err := readContainer[itemContainer](ctx, c, operation, itemPath(ratingKey), clientID, token, query)
	if err != nil {
		return Item{}, err
	}
	if len(out.Items) != 1 {
		return Item{}, fmt.Errorf("plex: %s: expected one metadata item", operation)
	}
	return out.Items[0], nil
}

func sectionPath(sectionID string) string { return "/library/sections/" + url.PathEscape(sectionID) }

func itemPath(ratingKey string) string { return "/library/metadata/" + url.PathEscape(ratingKey) }

func (c *Client) command(ctx context.Context, operation, method, path, clientID, token string, query url.Values) error {
	resp, err := c.request(ctx, operation, method, path, clientID, token, query)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}
