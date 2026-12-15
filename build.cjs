const { execFileSync } = require('node:child_process')
const { createHash } = require('node:crypto')
const { mkdirSync, readFileSync, writeFileSync, copyFileSync, chmodSync, renameSync } = require('node:fs')
const { name, version } = require('./package.json')
const url = 'https://github.com/yhagus/cx/releases/download/v' + version
const hashes = {}
function record(file) {
  hashes[file] = createHash('sha256').update(readFileSync('dist/' + file)).digest('hex')
}
mkdirSync('bin', { recursive: true })
mkdirSync('dist', { recursive: true })
for (const GOOS of ['darwin', 'linux', 'windows']) {
  for (const GOARCH of ['arm64', 'amd64']) {
    const file = `cx-${GOOS}-${GOARCH}` + (GOOS === 'windows' ? '.exe' : '')
    execFileSync('go', ['build', '-trimpath', '-ldflags=-s -w', '-o', 'bin/' + file, '.'], {
      env: { ...process.env, GOOS, GOARCH, CGO_ENABLED: '0' }, stdio: 'inherit'
    })
    chmodSync('bin/' + file, 0o755)
    copyFileSync('bin/' + file, 'dist/' + file)
    record(file)
  }
}
for (const file of ['install.sh', 'install.ps1']) {
  const windows = file.endsWith('.ps1')
  const lines = Object.entries(hashes)
    .filter(([key]) => key.startsWith('cx-') && key.endsWith('.exe') === windows)
    .map(([key, hash]) => windows ? `'${key}' = '${hash}'` : `${key}) expected=${hash} ;;`)
  const script = readFileSync(file, 'utf8').replace('RELEASE_URL', url)
    .replace('# RELEASE_DIGESTS', lines.join('\n'))
  writeFileSync('dist/' + file, script)
  record(file)
}
execFileSync('npm', ['pack', '--pack-destination', 'dist'], { stdio: 'inherit', shell: process.platform === 'win32' })
renameSync(`dist/${name}-${version}.tgz`, 'dist/cx-codex.tgz')
record('cx-codex.tgz')
copyFileSync('dist/cx-codex.tgz', 'dist/cx-codex-macos.tgz')
record('cx-codex-macos.tgz')
writeFileSync('dist/SHA256SUMS', Object.entries(hashes).map(([file, hash]) => hash + '  ' + file + '\n').join(''))
