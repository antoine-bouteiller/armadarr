/** Matches the home page exactly and any other section on itself or a descendant. */
export const isCurrentPath = (currentPath: string, href: string) =>
  href === '/' ? currentPath === '/' : currentPath === href || currentPath.startsWith(`${href}/`)
