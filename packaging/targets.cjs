// npm declares the supported hosts. Keep Node, Go and installer names together.
const { os, cpu } = require('../package.json')

const systems = {
  darwin: { go: 'darwin', uname: 'Darwin' },
  linux: { go: 'linux', uname: 'Linux' },
  win32: { go: 'windows' }
}
const architectures = {
  arm64: { go: 'arm64', uname: ['arm64', 'aarch64'], windows: 'Arm64' },
  x64: { go: 'amd64', uname: ['x86_64', 'amd64'], windows: 'X64' }
}

module.exports = os.flatMap(platform => cpu.map(arch => {
  const system = systems[platform]
  const machine = architectures[arch]
  const windows = platform === 'win32'
  return {
    platform, arch,
    GOOS: system.go,
    GOARCH: machine.go,
    file: `cx-${system.go}-${machine.go}${windows ? '.exe' : ''}`,
    installer: windows ? 'install.ps1' : 'install.sh',
    selector: windows ? machine.windows : machine.uname.map(name => `${system.uname}-${name}`).join('|')
  }
}))
