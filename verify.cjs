const { execFileSync } = require('node:child_process')
const { mkdtempSync, readFileSync, writeFileSync, mkdirSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { delimiter, join, resolve } = require('node:path')
const { pathToFileURL } = require('node:url')
const assert = require('node:assert/strict')
const windows = process.platform === 'win32'
const published = process.env.PUBLIC_RELEASE === 'true'
const home = mkdtempSync(join(tmpdir(), 'cx-test-'))
const env = { ...process.env, HOME: home, USERPROFILE: home, CX_BIN_DIR: join(home, 'curl') }
const run = (file, args, options) => execFileSync(file, args, { env, encoding: 'utf8', ...options })
const exe = windows ? 'cx.exe' : 'cx'
const release = 'https://github.com/yhagus/cx/releases/latest/download/'
const script = windows ? 'install.ps1' : 'install.sh'
const installer = join(home, script)
const install = () => windows
  ? run('pwsh', ['-NoProfile', '-File', installer])
  : run('sh', [installer])
if (published) {
  run(windows ? 'curl.exe' : 'curl', ['-fsSL', release + script, '-o', installer])
  install()
} else {
  const local = readFileSync('dist/' + script, 'utf8')
    .replace(/https:\/\/github.com\/yhagus\/cx\/releases\/download\/v[\d.]+/, pathToFileURL(resolve('dist')).href)
    .replace("=https", "=file")
  writeFileSync(installer, local)
  install()
  const before = readFileSync(join(env.CX_BIN_DIR, exe))
  writeFileSync(installer, local.replace(/[0-9a-f]{64}/g, '0'.repeat(64)))
  assert.throws(install, /Checksum mismatch/)
  assert.deepEqual(readFileSync(join(env.CX_BIN_DIR, exe)), before)
}
const prefix = join(home, 'npm')
const pkg = published ? release + 'cx-codex.tgz' : resolve('dist/cx-codex.tgz')
run('npm', ['install', '-g', '--prefix', prefix, '--no-audit', '--no-fund', pkg], { shell: windows })
const goBin = join(home, 'go-bin')
mkdirSync(goBin)
run('go', ['install', published ? 'github.com/yhagus/cx@latest' : '.'], {
  env: { ...process.env, GOBIN: goBin }
})
const stub = join(home, windows ? 'codex.exe' : 'codex')
run('go', ['build', '-o', stub, 'testdata/codex.go'], { env: process.env })
if (windows) delete env.Path
env.PATH = home + delimiter + process.env.PATH
const commands = [
  join(env.CX_BIN_DIR, exe),
  windows ? join(prefix, 'cx.cmd') : join(prefix, 'bin', 'cx'),
  join(goBin, exe)
]
for (const command of commands) {
  const cx = (...args) => run(command, args, { shell: command.endsWith('.cmd') })
  console.log(command, cx('--help').split('\n')[0])
  assert.ok(cx('--help').startsWith('cx ' + require('./package.json').version + ' '))
  assert.equal(cx().trim(), join(env.HOME, '.codex'))
  cx('add', 'work')
  assert.equal(readFileSync(join(env.HOME, '.cx', 'profiles', 'work', 'login-called')).length, 0)
  cx('use', 'work')
  assert.match(cx('status'), /work/)
  assert.equal(cx().trim(), join(env.HOME, '.cx', 'profiles', 'work'))
  writeFileSync(join(env.HOME, '.cx', 'config.toml'), '[fallback]\nenabled=false\n[warmup]\nenabled=true\n')
  assert.equal(cx().trim(), join(env.HOME, '.cx', 'profiles', 'work'))
  assert.match(cx('dashboard'), /cx  \/  accounts/)
  cx('remove', 'work')
  cx('restore', 'work')
  assert.match(cx('accounts'), /work/)
  cx('remove', 'work')
  cx('delete', 'work')
  cx('add', 'work')
  cx('delete', 'work')
  assert.doesNotMatch(cx('accounts'), /work/)
  env.HOME = env.USERPROFILE = mkdtempSync(join(tmpdir(), 'cx-test-'))
}
