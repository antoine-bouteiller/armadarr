package movie

// QualityByName finds the facts of a catalog quality, or returns the zero value.
func QualityByName(name string) Quality {
	for _, q := range allQualities {
		if q.Name == name {
			return q
		}
	}
	return Quality{}
}
