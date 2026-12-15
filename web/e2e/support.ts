import { spawn, spawnSync, type ChildProcess } from 'node:child_process'
import fs from 'node:fs'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
export const repoRoot = path.resolve(here, '../..')

async function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const server = net.createServer()
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => {
      const address = server.address()
      const port = typeof address === 'object' && address ? address.port : 0
      server.close(() => resolve(port))
    })
  })
}

async function waitForServer(url: string, child: ChildProcess, timeout = 10_000): Promise<void> {
  const started = Date.now()
  while (Date.now() - started < timeout) {
    if (child.exitCode !== null) throw new Error(`server exited with code ${child.exitCode}`)
    try {
      const response = await fetch(url)
      if (response.ok || response.status === 401) return
    } catch {
      // Server is not listening yet.
    }
    await new Promise((resolve) => setTimeout(resolve, 50))
  }
  throw new Error(`server did not start at ${url}`)
}

export class TestApp {
  readonly dir: string
  readonly binary: string
  readonly url: string
  private child: ChildProcess | null = null
  private logs = ''

  private constructor(dir: string, binary: string, port: number) {
    this.dir = dir
    this.binary = binary
    this.url = `http://127.0.0.1:${port}`
  }

  static async create(): Promise<TestApp> {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'gochat-e2e-'))
    const binary = path.join(dir, 'gochat')
    const port = await freePort()
    const app = new TestApp(dir, binary, port)
    const build = spawnSync('go', ['build', '-o', binary, './cmd/gochat'], { cwd: repoRoot, encoding: 'utf8' })
    if (build.status !== 0) throw new Error(`go build failed: ${build.stderr}`)
    const webRoot = path.join(repoRoot, 'web', 'dist')
    if (!fs.existsSync(path.join(webRoot, 'index.html'))) throw new Error('run npm run build in web/ before e2e')
    const config = `server:
  addr: "127.0.0.1:${port}"
  read_header_timeout: 5s
  web_root: ${JSON.stringify(webRoot)}
  public_url: ${JSON.stringify(app.url)}
  secure_cookies: false
database:
  path: ${JSON.stringify(path.join(dir, 'chat.db'))}
auth:
  session_ttl: 720h
  invite_ttl: 168h
storage:
  uploads_dir: ${JSON.stringify(path.join(dir, 'uploads'))}
  max_files_per_message: 5
  max_file_size: 10MiB
  user_quota: 1GiB
chat:
  socket_buffer_size: 1024
  message_buffer_size: 256
  max_message_size: 4096
  page_size: 50
  typing_timeout: 5s
`
    fs.writeFileSync(path.join(dir, 'config.yaml'), config)
    return app
  }

  bootstrapAdmin(login: string, displayName: string, password: string): void {
    const result = spawnSync(this.binary, ['-create-admin'], {
      cwd: this.dir,
      input: `${login}\n${displayName}\n${password}\n${password}\n`,
      encoding: 'utf8',
    })
    if (result.status !== 0) throw new Error(`bootstrap failed: ${result.stdout}\n${result.stderr}`)
  }

  async start(): Promise<void> {
    if (this.child) return
    const child = spawn(this.binary, [], { cwd: this.dir, stdio: ['ignore', 'pipe', 'pipe'] })
    child.stdout?.on('data', (chunk) => { this.logs += String(chunk) })
    child.stderr?.on('data', (chunk) => { this.logs += String(chunk) })
    this.child = child
    try {
      await waitForServer(this.url, child)
    } catch (err) {
      throw new Error(`${String(err)}\n${this.logs}`)
    }
  }

  async stop(): Promise<void> {
    const child = this.child
    if (!child) return
    this.child = null
    child.kill('SIGTERM')
    await new Promise<void>((resolve) => {
      const timer = setTimeout(() => { child.kill('SIGKILL'); resolve() }, 3000)
      child.once('exit', () => { clearTimeout(timer); resolve() })
    })
  }

  async restart(): Promise<void> {
    await this.stop()
    await this.start()
  }

  async cleanup(): Promise<void> {
    await this.stop()
    fs.rmSync(this.dir, { recursive: true, force: true })
  }
}
