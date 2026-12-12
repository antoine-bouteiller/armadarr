// Read by both the Vite plugin and `paraglide-js compile`, so the type check sees what the app runs.
const config = {
  emitTsDeclarations: true,
  outdir: './src/lib/paraglide',
  strategy: ['globalVariable', 'baseLocale'],
}

export default config
