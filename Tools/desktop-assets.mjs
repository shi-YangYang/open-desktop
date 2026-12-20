import { mkdir, readFile, writeFile } from 'node:fs/promises'
import { build } from 'esbuild'

const outdir = 'Desktop/ui/dist'
const { outputFiles } = await build({
  entryPoints: {
    style: 'Desktop/ui/src/style.css',
    app: 'Desktop/ui/src/App.tsx',
    encoder: 'Desktop/ui/src/encoder.ts',
  },
  bundle: true,
  loader: { '.svg': 'dataurl' },
  minify: true,
  target: 'es2022',
  legalComments: 'eof',
  outdir,
  write: false,
})

// Tauri embeds each asset. Keep its timestamp if esbuild produced the same bytes.
async function writeChanged(path, contents) {
  try {
    if ((await readFile(path)).equals(contents)) return
  } catch (error) {
    if (error.code !== 'ENOENT') throw error
  }
  await writeFile(path, contents)
}

await mkdir(outdir, { recursive: true })
await Promise.all([
  ...outputFiles.map(({ path, contents }) => writeChanged(path, contents)),
  writeChanged(`${outdir}/index.html`, await readFile('Desktop/ui/index.html')),
])
