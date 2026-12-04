package movie

var skippedCases = map[string]string{}

var skippedFixtures = map[string]string{
	"ParsingServiceTests/GetMovieFixture.cs":                          "Radarr's ParsingService maps names to its database with mocks; Armadarr's matching belongs to the library scan and grabbing.",
	"ParsingServiceTests/MapFixture.cs":                               "Radarr's ParsingService maps names to its database with mocks; Armadarr's matching belongs to the library scan and grabbing.",
	"ParsingServiceTests/ParseQualityDefinitionFixture.cs":            "Radarr's ParsingService maps names to its database with mocks; Armadarr's matching belongs to the library scan and grabbing.",
	"SceneCheckerFixture.cs":                                          "SceneChecker serves Radarr's release decisions, outside the parser surface.",
	"SlugParserFixture.cs":                                            "ToUrlSlug builds Radarr's URL slugs, outside the parser surface.",
	"RomanNumeralTests/RomanNumeralConversionFixture.cs":              "Roman numeral conversion serves Radarr's title search, outside the parser surface.",
	"HashedReleaseFixture.cs":                                         "It tests ParseMoviePath; Armadarr parses movie names only.",
	"ParserFixture.cs#should_normalize_imdbid":                        "NormalizeImdbId handles external IMDb ID input; ParseMovieTitle extracts IDs using ParseImdbId and does not normalize them.",
	"LanguageParserFixture.cs#should_parse_subtitle_language_english": "It tests ParseSubtitleLanguage for subtitle filenames; ParseMovieTitle uses ParseLanguages on the release name.",
	"LanguageParserFixture.cs#should_parse_subtitle_language":         "It tests ParseSubtitleLanguage for subtitle filenames; ParseMovieTitle uses ParseLanguages on the release name.",
	"LanguageParserFixture.cs#should_parse_subtitle_language_unknown": "It tests ParseSubtitleLanguage for subtitle filenames; ParseMovieTitle uses ParseLanguages on the release name.",
	"LanguageParserFixture.cs#should_parse_title_and_tags":            "It tests ParseSubtitleLanguageInformation for subtitle filenames; ParseMovieTitle does not parse subtitle titles or tags.",
	"LanguageParserFixture.cs#should_not_parse_false_title":           "It tests ParseSubtitleLanguageInformation for subtitle filenames; ParseMovieTitle does not parse subtitle titles or tags.",
}
