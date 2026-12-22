const { execFileSync } = require('node:child_process')
const { createHash } = require('node:crypto')
const { mkdtempSync, readFileSync, writeFileSync, mkdirSync, rmSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { delimiter, join, resolve } = require('node:path')
const { pathToFileURL } = require('node:url')
const assert = require('node:assert/strict')
const { version } = require('../../package.json')

process.chdir(resolve(__dirname, '../..'))
const windows = process.platform === 'win32'
const published = process.env.PUBLIC_RELEASE === 'true'
const release = 'https://github.com/yhagus/cx/releases/latest/download/'
const exe = windows ? 'cx.exe' : 'cx'
const work = mkdtempSync(join(tmpdir(), 'cx-test-'))
const env = { ...process.env, HOME: work, USERPROFILE: work, CX_BIN_DIR: join(work, 'curl') }
const run = (file, args, options) => execFileSync(file, args, { env, encoding: 'utf8', ...options })

// Check both installer formats on every runner, even when only one can run.
function verifyInstallers() {
  const shell = readFileSync('dist/install.sh', 'utf8')
  const powershell = readFileSync('dist/install.ps1', 'utf8')
  for (const { file, platform, selector } of require('../../packaging/targets.cjs')) {
    const hash = createHash('sha256').update(readFileSync(join('dist', file))).digest('hex')
    const script = platform === 'win32' ? powershell : shell
    const entry = script.split('\n').find(line => line.includes(file))
    assert.ok(entry && entry.includes(selector) && entry.includes(hash), `Bad installer entry for ${file}`)
  }
}

function installNative() {
  const script = windows ? 'install.ps1' : 'install.sh'
  const installer = join(work, script)
  const command = join(env.CX_BIN_DIR, exe)
  const install = () => windows
    ? run('pwsh', ['-NoProfile', '-File', installer])
    : run('sh', [installer])
  if (published) {
    run(windows ? 'curl.exe' : 'curl', ['-fsSL', release + script, '-o', installer])
    install()
    return command
  }
  const local = readFileSync('dist/' + script, 'utf8')
    .replace(`https://github.com/yhagus/cx/releases/download/v${version}`, pathToFileURL(resolve('dist')).href)
    .replace('=https', '=file')
  writeFileSync(installer, local)
  install()
  const before = readFileSync(command)
  writeFileSync(installer, local.replace(/[0-9a-f]{64}/g, '0'.repeat(64)))
  assert.throws(install, /Checksum mismatch/)
  assert.deepEqual(readFileSync(command), before)
  return command
}

function installNpm() {
  const prefix = join(work, 'npm')
  const pkg = published ? release + 'cx-codex.tgz' : resolve('dist/cx-codex.tgz')
  run('npm', ['install', '-g', '--prefix', prefix, '--no-audit', '--no-fund', pkg], { shell: windows })
  return windows ? join(prefix, 'cx.cmd') : join(prefix, 'bin', 'cx')
}

function installGo() {
  const goBin = join(work, 'go-bin')
  mkdirSync(goBin)
  run('go', ['install', published ? 'github.com/yhagus/cx@latest' : '.'], {
    env: { ...process.env, GOBIN: goBin }
  })
  return join(goBin, exe)
}

function verify(command) {
  const home = mkdtempSync(join(work, 'home-'))
  const session = { ...env, HOME: home, USERPROFILE: home, PATH: work + delimiter + process.env.PATH }
  if (windows) delete session.Path
  const cx = (...args) => run(command, args, { env: session, shell: command.endsWith('.cmd') })
  const help = cx('--help')
  console.log(command, help.split('\n')[0])
  assert.ok(help.startsWith('cx ' + version + ' '))
  const profile = join(home, '.cx', 'profiles', 'work')
  assert.equal(cx().trim(), join(home, '.codex'))
  cx('add', 'work')
  assert.equal(readFileSync(join(profile, 'login-called')).length, 0)
  cx('use', 'work')
  assert.match(cx('status'), /work/)
  assert.equal(cx().trim(), profile)
  const config = join(home, '.cx', 'config.toml')
  writeFileSync(config, '[fallback]\nenabled=false\n[warmup]\nenabled=true\n')
  assert.equal(cx().trim(), profile)
  if (!published) {
    assert.equal(cx('fallback', 'threshold').trim(), '0%')
    cx('fallback', 'threshold', '10')
    assert.equal(cx('fallback', 'threshold').trim(), '10%')
    assert.match(readFileSync(config, 'utf8'), /threshold_percent = 10/)
  }
  assert.match(cx('dashboard'), /cx  \/  accounts/)
  cx('remove', 'work')
  cx('restore', 'work')
  assert.match(cx('accounts'), /work/)
  cx('remove', 'work')
  cx('delete', 'work')
  cx('add', 'work')
  cx('delete', 'work')
  assert.doesNotMatch(cx('accounts'), /work/)
}

try {
  if (!published) verifyInstallers()
  const stub = join(work, windows ? 'codex.exe' : 'codex')
  run('go', ['build', '-o', stub, join(__dirname, 'testdata', 'codex.go')], { env: process.env })
  for (const install of [installNative, installNpm, installGo]) verify(install())
} finally {
  rmSync(work, { recursive: true, force: true, maxRetries: 3 })
}
