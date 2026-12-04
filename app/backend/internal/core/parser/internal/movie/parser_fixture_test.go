package movie

import (
	"testing"
)

func TestRemovesAccentsFromTitle(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_remove_accents_from_title", []fixtureValue[string]{
		{"Carniv\u00E0le", "carnivale"},
	}, assertCleanTitle)
}

func TestParsesMovieTitle(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_movie_title", []fixtureValue[string]{
		{"The.Movie.from.U.N.C.L.E.2015.1080p.BluRay.x264-SPARKS", "The Movie from U.N.C.L.E."},
		{"1776.1979.EXTENDED.720p.BluRay.X264-AMIABLE", "1776"},
		{"MY MOVIE (2016) [R][Action, Horror][720p.WEB-DL.AVC.8Bit.6ch.AC3].mkv", "MY MOVIE"},
		{"R.I.P.D.2013.720p.BluRay.x264-SPARKS", "R.I.P.D."},
		{"V.H.S.2.2013.LIMITED.720p.BluRay.x264-GECKOS", "V.H.S. 2"},
		{"This Is A Movie (1999) [IMDB #] <Genre, Genre, Genre> {ACTORS} !DIRECTOR +MORE_SILLY_STUFF_NO_ONE_NEEDS ?", "This Is A Movie"},
		{"We Are the Movie!.2013.720p.H264.mkv", "We Are the Movie!"},
		{"(500).Days.Of.Movie.(2009).DTS.1080p.BluRay.x264.NLsubs", "(500) Days Of Movie"},
		{"To.Live.and.Movie.in.L.A.1985.1080p.BluRay", "To Live and Movie in L.A."},
		{"A.I.Artificial.Movie.(2001)", "A.I. Artificial Movie"},
		{"A.Movie.Name.(1998)", "A Movie Name"},
		{"www.Torrenting.com - Movie.2008.720p.X264-DIMENSION", "Movie"},
		{"www.5MovieRulz.tc - Movie (2000) Malayalam HQ HDRip - x264 - AAC - 700MB.mkv", "Movie"},
		{"Movie: The Movie World 2013", "Movie: The Movie World"},
		{"Movie.The.Final.Chapter.2016", "Movie The Final Chapter"},
		{"Der.Movie.James.German.Bluray.FuckYou.Pso.Why.cant.you.follow.scene.rules.1998", "Der Movie James"},
		{"Movie.German.DL.AC3.Dubbed..BluRay.x264-PsO", "Movie"},
		{"Valana la Movie TRUEFRENCH BluRay 720p 2016 kjhlj", "Valana la Movie"},
		{"Mission Movie: Rogue Movie (2015)�[XviD - Ita Ac3 - SoftSub Ita]azione, spionaggio, thriller *Prima Visione* Team mulnic Tom Cruise", "Mission Movie: Rogue Movie"},
		{"Movie.Movie.2000.FRENCH..BluRay.-AiRLiNE", "Movie Movie"},
		{"My Movie 1999 German Bluray", "My Movie"},
		{"Leaving Movie by Movie (1897) [DVD].mp4", "Leaving Movie by Movie"},
		{"Movie.2018.1080p.AMZN.WEB-DL.DD5.1.H.264-NTG", "Movie"},
		{"Movie.Title.Imax.2018.1080p.AMZN.WEB-DL.DD5.1.H.264-NTG", "Movie Title"},
		{"World.Movie.Z.EXTENDED.2013.German.DL.1080p.BluRay.AVC-XANOR", "World Movie Z"},
		{"World.Movie.Z.2.EXTENDED.2013.German.DL.1080p.BluRay.AVC-XANOR", "World Movie Z 2"},
		{"G.I.Movie.Movie.2013.THEATRiCAL.COMPLETE.BLURAY-GLiMMER", "G.I. Movie Movie"},
		{"www.Torrenting.org - Movie.2008.720p.X264-DIMENSION", "Movie"},
		{"Fear Street 1994 (2021) 1080p WEBRip 5.1 x264 -YTS", "Fear Street 1994"},
		{"Blade Runner 2049 (2017) 1080p BluRay x264-RlsGrp", "Blade Runner 2049"},
		{"Wonder Woman 1984 (2020) WEBDL-2160p.mkv", "Wonder Woman 1984"},
		{"The.French.Movie.2013.720p.BluRay.x264 - ROUGH[PublicHD]", "The French Movie"},
		{"The.Good.German.2006.720p.BluRay.x264-RlsGrp", "The Good German"},
	}, movieValue(false, func(info Info) string { return info.Titles[0] }))
}

func TestParsesAnimeMovieTitle(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_anime_movie_title", []fixtureValue[movieDetails]{
		{"[MTBB] Kimi no Na wa. (2016) v2 [97681524].mkv", movieDetails{title: "Kimi no Na wa", group: "MTBB", year: 2016, checkYear: true}},
		{"[sam] Toward the Terra (1980) [BD 1080p TrueHD].mkv", movieDetails{title: "Toward the Terra", group: "sam", year: 1980, checkYear: true}},
		{"[Inka-Subs] Rokudenashi Blues 1993 (1993) [VHS]", movieDetails{title: "Rokudenashi Blues 1993", group: "Inka-Subs", year: 1993, checkYear: true}},
	}, assertMovieDetails)
}

func TestParsesAnimeMovieTitleWithoutYear(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_anime_movie_title_without_year", []fixtureValue[movieDetails]{
		{"[Arid] Cowboy Bebop - Knockin' on Heaven's Door v2 [00F4CDA0].mkv", movieDetails{title: "Cowboy Bebop - Knockin' on Heaven's Door", group: "Arid"}},
		{"[Baws] Evangelion 1.11 - You Are (Not) Alone v2 (1080p BD HEVC FLAC) [BF42B1C8].mkv", movieDetails{title: "Evangelion 1 11 - You Are (Not) Alone", group: "Baws"}},
		{"[Arid] 5 Centimeters per Second (BDRip 1920x1080 Hi10 FLAC) [FD8B6FF2].mkv", movieDetails{title: "5 Centimeters per Second", group: "Arid"}},
		{"[Baws] Evangelion 2.22 - You Can (Not) Advance (1080p BD HEVC FLAC) [56E7A5B8].mkv", movieDetails{title: "Evangelion 2 22 - You Can (Not) Advance", group: "Baws"}},
		{"[sam] Goblin Slayer - Goblin's Crown [BD 1080p FLAC] [CD298D48].mkv", movieDetails{title: "Goblin Slayer - Goblin's Crown", group: "sam"}},
		{"[Kulot] Violet Evergarden Gaiden Eien to Jidou Shuki Ningyou [Dual-Audio][BDRip 1920x804 HEVC FLACx2] [91FC62A8].mkv", movieDetails{title: "Violet Evergarden Gaiden Eien to Jidou Shuki Ningyou", group: "Kulot"}},
	}, assertMovieDetails)
}

func TestParsesGermanMovie(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_german_movie", []fixtureValue[movieDetails]{
		{"Movie.Aufbruch.nach.Pandora.Extended.2009.German.DTS.720p.BluRay.x264-SoW", movieDetails{title: "Movie Aufbruch nach Pandora", edition: "Extended", year: 2009, checkYear: true}},
		{"Drop.Movie.1994.German.AC3D.DL.720p.BluRay.x264-KLASSiGERHD", movieDetails{title: "Drop Movie", edition: "", year: 1994, checkYear: true}},
		{"Kick.Movie.2.2013.German.DTS.DL.720p.BluRay.x264-Pate", movieDetails{title: "Kick Movie 2", edition: "", year: 2013, checkYear: true}},
		{"Movie.Hills.2019.German.DL.AC3.Dubbed.1080p.BluRay.x264-muhHD", movieDetails{title: "Movie Hills", edition: "", year: 2019, checkYear: true}},
		{"96.Hours.Movie.3.EXTENDED.2014.German.DL.1080p.BluRay.x264-ENCOUNTERS", movieDetails{title: "96 Hours Movie 3", edition: "EXTENDED", year: 2014, checkYear: true}},
		{"Movie.War.Q.EXTENDED.CUT.2013.German.DL.1080p.BluRay.x264-HQX", movieDetails{title: "Movie War Q", edition: "EXTENDED CUT", year: 2013, checkYear: true}},
		{"Sin.Movie.2005.RECUT.EXTENDED.German.DL.1080p.BluRay.x264-DETAiLS", movieDetails{title: "Sin Movie", edition: "RECUT EXTENDED", year: 2005, checkYear: true}},
		{"2.Movie.in.L.A.1996.GERMAN.DL.720p.WEB.H264-SOV", movieDetails{title: "2 Movie in L.A.", edition: "", year: 1996, checkYear: true}},
		{"8.2019.GERMAN.720p.BluRay.x264-UNiVERSUM", movieDetails{title: "8", edition: "", year: 2019, checkYear: true}},
		{"Life.Movie.2014.German.DL.PAL.DVDR-ETM", movieDetails{title: "Life Movie", edition: "", year: 2014, checkYear: true}},
		{"Joe.Movie.2.EXTENDED.EDITION.2015.German.DL.PAL.DVDR-ETM", movieDetails{title: "Joe Movie 2", edition: "EXTENDED EDITION", year: 2015, checkYear: true}},
		{"Movie.EXTENDED.2011.HDRip.AC3.German.XviD-POE", movieDetails{title: "Movie", edition: "EXTENDED", year: 2011, checkYear: true}},
		{"Movie.Klasse.von.1999.1990.German.720p.HDTV.x264-NORETAiL", movieDetails{title: "Movie Klasse von 1999", edition: "", year: 1990, checkYear: true}},
		{"Movie.Squad.2016.EXTENDED.German.DL.AC3.BDRip.x264-hqc", movieDetails{title: "Movie Squad", edition: "EXTENDED", year: 2016, checkYear: true}},
		{"Movie.and.Movie.2010.Extended.Cut.German.DTS.DL.720p.BluRay.x264-HDS", movieDetails{title: "Movie and Movie", edition: "Extended Cut", year: 2010, checkYear: true}},
		{"Der.Movie.James.German.Bluray.FuckYou.Pso.Why.cant.you.follow.scene.rules.1998", movieDetails{title: "Der Movie James", edition: "", year: 1998, checkYear: true}},
		{"Der.Movie.Eine.Unerwartete.Reise.Extended.German.720p.BluRay.x264-EXQUiSiTE", movieDetails{title: "Der Movie Eine Unerwartete Reise", edition: "Extended", year: 0, checkYear: true}},
		{"Movie.Weg.des.Kriegers.EXTENDED.German.720p.BluRay.x264-EXQUiSiTE", movieDetails{title: "Movie Weg des Kriegers", edition: "EXTENDED", year: 0, checkYear: true}},
		{"Die.Unfassbaren.Movie.Name.EXTENDED.German.DTS.720p.BluRay.x264-RHD", movieDetails{title: "Die Unfassbaren Movie Name", edition: "EXTENDED", year: 0, checkYear: true}},
		{"Die Unfassbaren Movie Name EXTENDED German DTS 720p BluRay x264-RHD", movieDetails{title: "Die Unfassbaren Movie Name", edition: "EXTENDED", year: 0, checkYear: true}},
		{"Passengers.German.DL.AC3.Dubbed..BluRay.x264-PsO", movieDetails{title: "Passengers", edition: "", year: 0, checkYear: true}},
		{"Das.A.Team.Der.Film.Extended.Cut.German.720p.BluRay.x264-ANCIENT", movieDetails{title: "Das A Team Der Film", edition: "Extended Cut", year: 0, checkYear: true}},
		{"Cars.2.German.DL.720p.BluRay.x264-EmpireHD", movieDetails{title: "Cars 2", edition: "", year: 0, checkYear: true}},
		{"Die.fantastische.Reise.des.Dr.Dolittle.2020.German.DL.LD.1080p.WEBRip.x264-PRD", movieDetails{title: "Die fantastische Reise des Dr. Dolittle", edition: "", year: 2020, checkYear: true}},
		{"Der.Film.deines.Lebens.German.2011.PAL.DVDR-ETM", movieDetails{title: "Der Film deines Lebens", edition: "", year: 2011, checkYear: true}},
		{"Kick.Ass.2.2013.German.DTS.DL.720p.BluRay.x264-Pate_", movieDetails{title: "Kick Ass 2", edition: "", year: 2013, checkYear: true}},
		{"The.Good.German.2006.GERMAN.720p.HDTV.x264-RLsGrp", movieDetails{title: "The Good German", edition: "", year: 2006, checkYear: true}},
	}, assertMovieDetails)
}

func TestParsesMovieAlternativeTitles(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_movie_alternative_titles", []fixtureValue[[]string]{
		{"L'hypothèse.du.movie.volé.AKA.The.Hypothesis.of.the.Movie.Title.1978.1080p.CINET.WEB-DL.AAC2.0.x264-Cinefeel.mkv", []string{"L'hypothèse du movie volé AKA The Hypothesis of the Movie Title", "L'hypothèse du movie volé", "The Hypothesis of the Movie Title"}},
		{"Skjegg.AKA.Rox.Beard.1965.CD1.CRiTERiON.DVDRip.XviD-KG.avi", []string{"Skjegg AKA Rox Beard", "Skjegg", "Rox Beard"}},
		{"Kjeller.chitai.AKA.Basement.of.Shame.1956.1080p.BluRay.x264.FLAC.1.0.mkv", []string{"Kjeller chitai AKA Basement of Shame", "Kjeller chitai", "Basement of Shame"}},
		{"Radarr.Under.Water.(aka.Beneath.the.Code.Freeze).1997.DVDRip.x264.CG-Grzechsin.mkv", []string{"Radarr Under Water (aka Beneath the Code Freeze)", "Radarr Under Water", "Beneath the Code Freeze"}},
		{"Radarr.prodavet. AKA.Radarr.Shift.2005.DVDRip.x264-HANDJOB.mkv", []string{"Radarr prodavet  AKA Radarr Shift", "Radarr prodavet", "Radarr Shift"}},
		{"AKA.2002.DVDRip.x264-HANDJOB.mkv", []string{"AKA"}},
		{"KillRoyWasHere.2000.BluRay.1080p.DTS.x264.dxva-EuReKA.mkv", []string{"KillRoyWasHere"}},
		{"Aka Rox (2008).avi", []string{"Aka Rox"}},
		{"Return Earth to Normal 'em High aka World 2 (2022) 1080p.mp4", []string{"Return Earth to Normal 'em High aka World 2", "Return Earth to Normal 'em High", "World 2"}},
		{"Енола Голмс / Enola Holmes (2020) UHD WEB-DL 2160p 4K HDR H.265 Ukr/Eng | Sub Ukr/Eng", []string{"Енола Голмс / Enola Holmes", "Енола Голмс", "Enola Holmes"}},
		{"Mon cousin a.k.a. My Cousin 2020 1080p Blu-ray DD 5.1 x264.mkv", []string{"Mon cousin AKA My Cousin", "Mon cousin", "My Cousin"}},
		{"Sydney A.K.A. Hard Eight 1996 1080p AMZN WEB-DL DD+ 2.0 H.264.mkv", []string{"Sydney AKA Hard Eight", "Sydney", "Hard Eight"}},
	}, assertAlternativeTitles)
}

func TestParsesMovieFolderName(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_movie_folder_name", []fixtureValue[string]{
		{"(1995) Movie Name", "Movie Name"},
	}, movieValue(true, func(info Info) string { return info.Titles[0] }))
}

func TestParsesMovieYear(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_movie_year", []fixtureValue[int]{
		{"1776.1979.EXTENDED.720p.BluRay.X264-AMIABLE", 1979},
		{"Movie Name FRENCH BluRay 720p 2016 kjhlj", 2016},
		{"Der.Movie.German.Bluray.FuckYou.Pso.Why.cant.you.follow.scene.rules.1998", 1998},
		{"Movie Name (1897) [DVD].mp4", 1897},
		{"Fear Street 1994 (2021) 1080p WEBRip 5.1 x264 -YTS", 2021},
		{"World Movie Z Movie [2023]", 2023},
		{"Movie Title 1984 2020 IMAX 1080p UHD BluRay DD+7.1 DoVi x265-GROUP", 2020},
		{"Movie Title 1984 (2020) 1080p 3D Blu-ray Remux Atmos 7.1 AVC-GROUP", 2020},
	}, movieValue(false, func(info Info) int { return info.Year }))
}

func TestParsesTmdbId(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_tmdb_id", []fixtureValue[int]{
		{"Movie Name (2016) {tmdbid-43074}", 43074},
		{"Movie Name (2016) [tmdb-43074]", 43074},
		{"Movie Name (2016) {tmdb-43074}", 43074},
		{"Movie Name (2016) {tmdb-2020}", 2020},
	}, movieValue(false, func(info Info) int { return info.TmdbID }))
}

func TestNotParseWrongLanguageInTitle(t *testing.T) {
	runFixtureInputs(t, "ParserFixture.should_not_parse_wrong_language_in_title", []string{
		"The.Italian.Movie.2025.720p.BluRay.X264-AMIABLE",
		"The.French.Movie.2013.720p.BluRay.x264 - ROUGH[PublicHD]",
		"The.German.Doctor.2013.LIMITED.DVDRip.x264-RedBlade",
		"The.Good.German.2006.720p.HDTV.x264-TVP",
		"German.Lancers.2019.720p.BluRay.x264-UNiVERSUM",
		"The.German.2019.720p.BluRay.x264-UNiVERSUM",
		"Movie Name (2016) BluRay 1080p DTS-ES AC3 x264-3Li",
	}, assertMovieLanguages(true, 1, 0))
}

func TestParsesHardcodedSubs(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_hardcoded_subs", []fixtureValue[string]{
		{"Movie.Title.2016.1080p.KORSUB.WEBRip.x264.AAC2.0-RADARR", "KORSUB"},
		{"Movie.Title.2016.1080p.KORSUBS.WEBRip.x264.AAC2.0-RADARR", "KORSUBS"},
		{"Movie Title 2017 HC 720p HDRiP DD5 1 x264-LEGi0N", "Generic Hardcoded Subs"},
		{"Movie.Title.2017.720p.SUBBED.HDRip.V2.XViD-26k.avi", "Generic Hardcoded Subs"},
		{"Movie.Title.2000.1080p.BlueRay.x264.DTS.RoSubbed-playHD", ""},
		{"Movie Title! 2018 [Web][MKV][h264][480p][AAC 2.0][Softsubs]", ""},
		{"Movie Title! 2019 [HorribleSubs][Web][MKV][h264][848x480][AAC 2.0][Softsubs(HorribleSubs)]", ""},
		{"Movie Title! 2024 [Web][x265][1080p][EAC3][MultiSubs]", ""},
	}, movieValue(false, func(info Info) string { return info.HardcodedSubs }))
}

func TestParsesImdbInTitle(t *testing.T) {
	runFixtureValues(t, "ParserFixture.should_parse_imdb_in_title", []fixtureValue[string]{
		{"That Italian Movie 2008 [tt1234567] 720p BluRay X264", "tt1234567"},
		{"That Italian Movie 2008 [tt12345678] 720p BluRay X264", "tt12345678"},
	}, movieValue(true, func(info Info) string { return info.ImdbID }))
}
