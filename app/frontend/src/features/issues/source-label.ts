// Jobs and the other sources that report issues, named for the operator.
const labels = new Map([
  ['downloads.activity', 'Download activity'],
  ['downloads.import', 'Download import'],
  ['downloads.poller', 'Download clients'],
  ['grabbing.search_missing', 'Missing search'],
  ['indexers.calls', 'Indexers'],
  ['indexers.prune', 'Prune indexer statistics'],
  ['library.refresh', 'Metadata refresh'],
  ['library.remove_season', 'Season removal'],
  ['library.scan', 'Library scan'],
  ['profiles.sync', 'TRaSH guide sync'],
  ['rss.sync', 'RSS sync'],
  ['transcoding.library', 'Library transcoding'],
])

/** The label of a job or issue source, or its name when it has none. */
export const sourceLabel = (name: string) => labels.get(name) ?? name
