package requests

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
)

func movieReleases(releases tmdb.RegionalReleases, region string) (string, []ReleaseDate) {
	localCert, localDates := releasesForRegion(releases, region)
	usCert, usDates := releasesForRegion(releases, "US")
	var dates []ReleaseDate
	for _, kind := range []int{3, 4, 5} {
		if date := cmp.Or(localDates[kind], usDates[kind]); date != "" {
			dates = append(dates, ReleaseDate{Type: kind, Date: dateOnly(date)})
		}
	}
	return cmp.Or(localCert, usCert), dates
}

func releasesForRegion(releases tmdb.RegionalReleases, region string) (string, map[int]string) {
	var certificate, certifiedOn string
	dates := make(map[int]string)
	for _, country := range releases.Results {
		if country.Region != region {
			continue
		}
		for _, item := range country.Dates {
			if yearOf(item.Date) == 0 {
				continue
			}
			if item.Certification != "" && (certifiedOn == "" || earlierRelease(item.Date, certifiedOn)) {
				certificate, certifiedOn = item.Certification, item.Date
			}
			if date := dates[item.Type]; date == "" || earlierRelease(item.Date, date) {
				dates[item.Type] = item.Date
			}
		}
	}
	return certificate, dates
}

func earlierRelease(first, second string) bool {
	left, leftErr := time.Parse(time.RFC3339Nano, first)
	right, rightErr := time.Parse(time.RFC3339Nano, second)
	if leftErr == nil && rightErr == nil {
		return left.Before(right)
	}
	return first < second
}

func seriesRating(show tmdb.TitleDetails, region string) string {
	var fallback string
	for _, result := range show.ContentRatings.Results {
		if result.Rating == "" {
			continue
		}
		if result.Region == region {
			return result.Rating
		}
		if result.Region == "US" {
			fallback = cmp.Or(fallback, result.Rating)
		}
	}
	return fallback
}

func keyCrew(creators, credits []tmdb.Credit) []CrewMember {
	type person struct {
		id   int
		name string
	}
	indices := make(map[person]int)
	var crew []CrewMember
	add := func(credit tmdb.Credit, job string) {
		key := person{id: credit.ID}
		if key.id == 0 {
			key.name = credit.Name
		}
		index, found := indices[key]
		if !found {
			if len(crew) == 6 || credit.Name == "" {
				return
			}
			indices[key] = len(crew)
			crew = append(crew, CrewMember{Name: credit.Name, Jobs: []string{job}})
		} else if !slices.Contains(crew[index].Jobs, job) {
			crew[index].Jobs = append(crew[index].Jobs, job)
		}
	}
	for _, creator := range creators {
		add(creator, "Creator")
	}
	for _, credit := range credits {
		switch credit.Job {
		case "Director", "Screenplay", "Writer", "Story", "Novel":
			add(credit, credit.Job)
		}
	}
	return crew
}

func cast(credits []tmdb.Credit) []CastMember {
	ordered := slices.Clone(credits)
	slices.SortStableFunc(ordered, func(first, second tmdb.Credit) int { return cmp.Compare(first.Order, second.Order) })
	var result []CastMember
	for _, credit := range ordered[:min(len(ordered), 20)] {
		character := credit.Character
		if len(credit.Roles) > 0 {
			var roles []string
			for _, role := range credit.Roles {
				if role.Character != "" && !slices.Contains(roles, role.Character) {
					roles = append(roles, role.Character)
				}
			}
			character = cmp.Or(strings.Join(roles, " / "), character)
		}
		result = append(result, CastMember{Name: credit.Name, Character: character, ProfilePath: credit.ProfilePath})
	}
	return result
}

func trailer(videos []tmdb.Video, language string) string {
	var key string
	best := 0
	for _, video := range videos {
		if video.Site != "YouTube" || video.Type != "Trailer" || video.Key == "" || (video.Language != language && video.Language != "en") {
			continue
		}
		score := 1
		if video.Official {
			score += 2
		}
		if video.Language == language {
			score++
		}
		if score > best {
			best, key = score, video.Key
		}
	}
	return key
}

func names(values []tmdb.Named) []string {
	var result []string
	for _, value := range values {
		if value.Name != "" {
			result = append(result, value.Name)
		}
	}
	return result
}
