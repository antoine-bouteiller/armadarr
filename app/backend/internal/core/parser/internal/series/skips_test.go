package series

var skippedCases = map[string]string{}

var skippedFixtures = map[string]string{
	"ParsingServiceTests/GetEpisodesFixture.cs": "Sonarr's ParsingService maps names to its database with mocks; Armadarr's MatchEpisodes replaces the episode lookup and has its own tests.",
	"ParsingServiceTests/GetSeriesFixture.cs":   "Sonarr's ParsingService maps names to its database with mocks; Armadarr's MatchEpisodes replaces the episode lookup and has its own tests.",
	"ParsingServiceTests/MapFixture.cs":         "Sonarr's ParsingService maps names to its database with mocks; Armadarr's MatchEpisodes replaces the episode lookup and has its own tests.",
	"SceneCheckerFixture.cs":                    "SceneChecker serves Sonarr's release decisions, outside the parser surface.",
	"ReleaseComparerFixture.cs":                 "ReleaseComparer serves Sonarr's release decisions, outside the parser surface.",
	"SeasonNumbersFormatterFixture.cs":          "SeasonNumbersFormatter formats Sonarr's UI text, outside the parser surface.",
	"ValidateParsedEpisodeInfoFixture.cs":       "It validates a parse against Sonarr's series types inside ParsingService; Armadarr's MatchEpisodes owns series types.",
}
