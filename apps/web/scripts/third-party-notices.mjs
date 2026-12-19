// 번들에 들어간 서드파티 패키지의 라이선스 고지를 한 파일로 만든다 (docs/licenses.md 「고지 파일」).
// 브라우저로 보내는 번들은 배포라서 MIT·BSD 등의 저작권 고지를 함께 둔다.
// 웹(vite.config.ts)은 rollup 이 청크에 그린 모듈, 문서 사이트(apps/docs/docusaurus.config.js)는 webpack 클라이언트 빌드의
// 모듈을 넘긴다. 빌드 도구처럼 번들에 들어가지 않는 의존성은 넣지 않는다.
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

export const NOTICES_FILE = 'THIRD-PARTY-NOTICES.txt'
const LICENSE_FILE = /^(licen[cs]e|copying|notice)([.-].*)?$/i

/** 모듈 파일 경로 → 그 모듈이 든 패키지 디렉터리 (node_modules 밖이면 null). 중첩 node_modules 는 가장 안쪽 */
function packageDir(file) {
  const path = file.replace(/^\0/, '').split('?')[0]
  const at = path.lastIndexOf('/node_modules/')
  if (at === -1) return null
  const parts = path.slice(at + '/node_modules/'.length).split('/')
  const name = parts[0].startsWith('@') ? `${parts[0]}/${parts[1]}` : parts[0]
  return `${path.slice(0, at)}/node_modules/${name}`
}

/** 모듈 파일 경로들로 고지 파일 내용을 만든다 */
export function renderNotices(moduleFiles) {
  const entries = new Map()
  for (const dir of new Set([...moduleFiles].map(packageDir).filter(Boolean))) {
    if (!existsSync(join(dir, 'package.json'))) continue
    const meta = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8'))
    const id = `${meta.name}@${meta.version}`
    if (entries.has(id)) continue
    const repo = typeof meta.repository === 'string' ? meta.repository : meta.repository?.url
    const texts = readdirSync(dir)
      .filter((f) => LICENSE_FILE.test(f))
      .sort()
      .map((f) => readFileSync(join(dir, f), 'utf8').trim())
    entries.set(
      id,
      [
        id,
        `License: ${meta.license ?? 'not declared'}`,
        `Source: ${repo ?? `https://www.npmjs.com/package/${meta.name}/v/${meta.version}`}`,
        '',
        texts.length ? texts.join('\n\n') : '(no license file in the package; see the source repository)',
      ].join('\n'),
    )
  }
  const body = [...entries.keys()].sort().map((id) => entries.get(id))
  const header = [
    'Third-party software notices',
    '',
    `This software includes the ${body.length} open source packages below.`,
    'Each entry gives the license and where to get the source code of that package.',
  ].join('\n')
  return `${header}\n\n${'='.repeat(72)}\n\n${body.join(`\n\n${'-'.repeat(72)}\n\n`)}\n`
}
