// Read by both the Vite plugin and `paraglide-js compile`, so the type check sees what the app runs.
const config = {
  emitTsDeclarations: true,
  outdir: './src/lib/paraglide',
  // GlobalVariable holds the locale once resolved, so a story can switch it.
  strategy: ['globalVariable', 'preferredLanguage', 'baseLocale'],
}

export default config
