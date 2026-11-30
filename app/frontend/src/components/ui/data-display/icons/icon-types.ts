type IconSize = 'xs' | 'sm' | 'md' | 'lg' | 'xl'

type IconAccessibilityProps = { 'aria-hidden'?: true; 'aria-label'?: never } | { 'aria-hidden'?: never; 'aria-label': string }

/** Icons are decorative by default; an aria-label makes one informative. */
export type IconProps = IconAccessibilityProps & { size?: IconSize }
