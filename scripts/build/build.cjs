const { execFileSync } = require('node:child_process')
const { createHash } = require('node:crypto')
const { mkdirSync, readFileSync, writeFileSync, copyFileSync, chmodSync, renameSync } = require('node:fs')
const { resolve } = require('node:path')
const { name, version } = require('../../package.json')
const targets = require('../../packaging/targets.cjs')

process.chdir(resolve(__dirname, '../..'))
const hashes = {}
function record(file) {
  hashes[file] = createHash('sha256').update(readFileSync('dist/' + file)).digest('hex')
}

function buildBinary({ GOOS, GOARCH, file }) {
  execFileSync('go', ['build', '-trimpath', '-ldflags=-s -w', '-o', 'bin/' + file, '.'], {
    env: { ...process.env, GOOS, GOARCH, CGO_ENABLED: '0' }, stdio: 'inherit'
  })
  chmodSync('bin/' + file, 0o755)
  copyFileSync('bin/' + file, 'dist/' + file)
  record(file)
}

function buildInstaller(script) {
  const entries = targets.filter(t => t.installer === script).map(({ selector, file }) => {
    const hash = hashes[file]
    return script === 'install.ps1'
      ? `'${selector}' = @{ File = '${file}'; SHA256 = '${hash}' }`
      : `${selector}) asset=${file}; expected=${hash} ;;`
  })
  const template = readFileSync('packaging/installers/' + script, 'utf8')
  if (!template.includes('# RELEASE_TARGETS') || !template.includes('RELEASE_URL')) {
    throw new Error(`Missing release placeholder in ${script}`)
  }
  const output = template.replace('RELEASE_URL', `https://github.com/yhagus/cx/releases/download/v${version}`)
    .replace(/^([ \t]*)# RELEASE_TARGETS/m, (_, indent) => entries.map(line => indent + line).join('\n'))
  writeFileSync('dist/' + script, output)
  record(script)
}

function pack() {
  execFileSync('npm', ['pack', '--pack-destination', 'dist'], { stdio: 'inherit', shell: process.platform === 'win32' })
  renameSync(`dist/${name}-${version}.tgz`, 'dist/cx-codex.tgz')
  record('cx-codex.tgz')
  copyFileSync('dist/cx-codex.tgz', 'dist/cx-codex-macos.tgz')
  record('cx-codex-macos.tgz')
}

mkdirSync('bin', { recursive: true })
mkdirSync('dist', { recursive: true })
for (const target of targets) buildBinary(target)
for (const script of new Set(targets.map(t => t.installer))) buildInstaller(script)
pack()
writeFileSync('dist/SHA256SUMS', Object.entries(hashes).map(([file, hash]) => hash + '  ' + file + '\n').join(''))
