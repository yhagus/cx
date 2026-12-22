#!/usr/bin/env node
const { join } = require('node:path')
const { spawnSync } = require('node:child_process')
const target = require('../targets.cjs').find(t => t.platform === process.platform && t.arch === process.arch)
if (!target) throw new Error(`Unsupported cx platform: ${process.platform}-${process.arch}`)
const exe = join(__dirname, '..', '..', 'bin', target.file)
const args = process.argv.slice(2)
if (process.platform !== 'win32' && process.execve) {
  process.execve(exe, [exe, ...args], process.env)
}
const result = spawnSync(exe, args, { stdio: 'inherit' })
if (result.error) throw result.error
process.exitCode = result.status ?? 1
