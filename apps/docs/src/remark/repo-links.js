// docs/ 밖을 가리키는 상대 링크(README, 차트, 스크립트 등)를 공개 저장소의 GitHub 주소로 바꾼다.
// docs/ 안의 문서 링크는 docs/ 기준 경로(/start/local.md)로 바꾼다. Docusaurus 는 이 꼴을 번역 폴더 → 원본 순으로
// 찾지만, ../ 상대 경로는 원본 파일만 보므로 번역이 있는 문서를 가리키면 영어 빌드에서 깨진다.
// 번역 문서(i18n/<locale>/.../current)는 원본 docs/ 의 같은 자리에 있는 것으로 보고 푼다.
import fs from 'node:fs'
import path from 'node:path'

const LOCALIZED = /[/\\]i18n[/\\][^/\\]+[/\\]docusaurus-plugin-content-docs[/\\]current[/\\]/

function walk(node, fn) {
  fn(node)
  for (const child of node.children ?? []) walk(child, fn)
}

export default function repoLinks({ repo, docsDir }) {
  const repoRoot = path.dirname(docsDir)
  return (tree, file) => {
    const match = file.path.match(LOCALIZED)
    const source = match ? path.join(docsDir, file.path.slice(match.index + match[0].length)) : file.path
    walk(tree, (node) => {
      if (node.type !== 'link' || /^([a-z]+:|#|\/)/i.test(node.url)) return
      const [target, hash = ''] = node.url.split('#')
      const abs = path.resolve(path.dirname(source), target)
      if (abs.startsWith(docsDir + path.sep)) {
        if (abs.endsWith('.md')) node.url = `/${path.relative(docsDir, abs).split(path.sep).join('/')}${hash ? `#${hash}` : ''}`
        return
      }
      const rel = path.relative(repoRoot, abs).split(path.sep).join('/')
      const kind = fs.existsSync(abs) && fs.statSync(abs).isDirectory() ? 'tree' : 'blob'
      node.url = `${repo}/${kind}/main/${rel}${hash ? `#${hash}` : ''}`
    })
  }
}
