#!/usr/bin/env node
const { join } = require('node:path')
const { spawnSync } = require('node:child_process')
const windows = process.platform === 'win32'
const os = windows ? 'windows' : process.platform
const arch = process.arch === 'x64' ? 'amd64' : process.arch
const exe = join(__dirname, 'bin', `cx-${os}-${arch}${windows ? '.exe' : ''}`)
const args = process.argv.slice(2)
if (!windows && process.execve) {
  process.execve(exe, [exe, ...args], process.env)
}
const result = spawnSync(exe, args, { stdio: 'inherit' })
if (result.error) throw result.error
process.exitCode = result.status ?? 1
