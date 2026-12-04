package series

import (
	"testing"
)

func TestProperlyParseHashedReleases(t *testing.T) {
	for _, tc := range []struct {
		path         string
		title        string
		quality      Quality
		releaseGroup string
	}{
		{osAgnostic("C:\\Test\\Some.Hashed.Release.S01E01.720p.WEB-DL.AAC2.0.H.264-Mercury\\0e895c37245186812cb08aab1529cf8ee389dd05.mkv"), "Some Hashed Release", qualityWEBDL720p, "Mercury"},
		{osAgnostic("C:\\Test\\0e895c37245186812cb08aab1529cf8ee389dd05\\Some.Hashed.Release.S01E01.720p.WEB-DL.AAC2.0.H.264-Mercury.mkv"), "Some Hashed Release", qualityWEBDL720p, "Mercury"},
		{osAgnostic("C:\\Test\\Fake.Dir.S01E01-Test\\yrucreM-462.H.0.2CAA.LD-BEW.p027.10E10S.esaeleR.dehsaH.emoS.mkv"), "Some Hashed Release", qualityWEBDL720p, "Mercury"},
		{osAgnostic("C:\\Test\\Fake.Dir.S01E01-Test\\yrucreM-LN 1.5DD LD-BEW P0801 10E10S esaeleR dehsaH emoS.mkv"), "Some Hashed Release", qualityWEBDL1080p, "Mercury"},
		{osAgnostic("C:\\Test\\Title.S01E10.DVDRip.XviD-SONARR\\AHFMZXGHEWD660.mkv"), "Title", qualityDVD, "SONARR"},
		{osAgnostic("C:\\Test\\Show Title.S02E12.1080p.BluRay.x264-SONARR\\Backup_72023S02-12.mkv"), "Show Title", qualityBluray1080p, "SONARR"},
		{osAgnostic("C:\\Test\\Title S04E08 Chupacabra 720p WEB-DL DD5 1 H 264-ECI\\123.mkv"), "Title", qualityWEBDL720p, "ECI"},
		{osAgnostic("C:\\Test\\Title S04E08 Chupacabra 720p WEB-DL DD5 1 H 264-ECI\\abc.mkv"), "Title", qualityWEBDL720p, "ECI"},
		{osAgnostic("C:\\Test\\Title S04E08 Chupacabra 720p WEB-DL DD5 1 H 264-ECI\\b00bs.mkv"), "Title", qualityWEBDL720p, "ECI"},
		{osAgnostic("C:\\Test\\The.Show.Title.S02E23.720p.HDTV.x264-NZBgeek/cgajsofuejsa501.mkv"), "The Show Title", qualityHDTV720p, "NZBgeek"},
		{osAgnostic("C:\\Test\\Show.Title.S03E04.1080p.WEB-DL.DD5.1.H264-RARBG\\170424_26.mkv"), "Show Title", qualityWEBDL1080p, "RARBG"},
		{osAgnostic("C:\\Test\\XxQVHK4GJMP3n2dLpmhW\\XxQVHK4GJMP3n2dLpmhW\\MKV\\010E70S.nuF.fo.snoS.mkv"), "Sons of Fun", qualityHDTV720p, ""},
		{osAgnostic("50E50S.denorD.mkv"), "Droned", qualityHDTV720p, ""},
		{osAgnostic("C:\\Test\\XxQVHK4GJMP3n2dLpmhW\\XxQVHK4GJMP3n2dLpmhW\\50E50S.denorD.mkv"), "Droned", qualityHDTV720p, ""},
		{osAgnostic("C:\\Test\\Series.Title.S02E24.720p.HDTV.H.264\\abc.xyz.af6021c37f7852.mkv"), "Series Title", qualityHDTV720p, ""},
		{osAgnostic("C:\\Test\\tv\\Series.Title.S04E03.Episode.Name.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb\\cwnOJYks5E2WP7zGuzPkdkRK3JkWw0.mkv"), "Series Title", qualityWEBDL1080p, "NTb"},
		{osAgnostic("C:\\Test\\tv\\Series.Title.2017.S04E07.Episode.Name.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb/s2e2fYzx5xJhuBjHn5ZXE07Ebi.mkv"), "Series Title 2017", qualityWEBDL1080p, "NTb"},
		{osAgnostic("C:\\Test\\tv\\Series.Title.S04E03.Episode.Name.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb\\zM0vnVU1SoV4uwTihfzTHkYmJPBemgN3MqXG1fY.mkv"), "Series Title", qualityWEBDL1080p, "NTb"},
		{osAgnostic("C:\\Test\\tv\\Series.Title.2019.S02E02.The.Episode.of.Names.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb/46XuzmawYQeUBwNdH2Hw2996.mkv"), "Series Title 2019", qualityWEBDL1080p, "NTb"},
		{osAgnostic("C:\\Test\\Fake.Dir.S01E01-Test\\11E-20S seires.mkv"), "series", qualityHDTV720p, ""},
	} {
		runFixture(t, "HashedReleaseFixture.should_properly_parse_hashed_releases", tc.path, func(f *fixtureCheck) {
			result, ok := ParsePath(f.s, tc.path)
			wantEqual(f, "parse success", ok, true)
			wantEqual(f, "SeriesTitle", result.SeriesTitle, tc.title)
			wantEqual(f, "Quality.Quality", result.Quality.Quality, tc.quality)
			wantEqual(f, "ReleaseGroup", result.ReleaseGroup, tc.releaseGroup)
		})
	}
}
