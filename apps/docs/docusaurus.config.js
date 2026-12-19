// 공개 문서 사이트. 원본은 저장소의 docs/ (한국어), 영어는 i18n/en 에 핵심 문서부터 번역한다.
import { writeFileSync } from 'node:fs'
import path from 'node:path'
import { NOTICES_FILE, renderNotices } from '../web/scripts/third-party-notices.mjs'
import repoLinks from './src/remark/repo-links.js'
import stepStrip from './src/remark/step-strip.js'

const repo = 'https://github.com/yun4010608-netizen/osi-platform'
const docsDir = path.resolve('../../docs')

// 콘솔 바탕에 프롬프트·키워드만 라임 (웹 앱 Control Plane 과 같은 색)
const codeTheme = {
  plain: { color: '#D7DCE3', backgroundColor: '#0E1116' },
  styles: [
    { types: ['comment', 'prolog', 'doctype', 'cdata'], style: { color: '#7D8694' } },
    { types: ['keyword', 'builtin', 'function', 'important', 'atrule', 'selector'], style: { color: '#C5F24A' } },
    { types: ['string', 'char', 'attr-value', 'url'], style: { color: '#A9C7FF' } },
    { types: ['number', 'boolean', 'constant'], style: { color: '#F2C894' } },
    { types: ['punctuation', 'operator'], style: { color: '#AEB6C2' } },
    { types: ['property', 'tag', 'attr-name', 'variable'], style: { color: '#E8EBEF' } },
  ],
}

/** 브라우저 번들(webpack 클라이언트 빌드)에 들어간 서드파티 패키지의 라이선스 고지를 언어별 출력에 THIRD-PARTY-NOTICES.txt 로 둔다 */
function thirdPartyNotices() {
  const files = new Set()
  return {
    name: 'third-party-notices',
    configureWebpack(_config, isServer) {
      if (isServer) return {}
      const collect = (compilation) =>
        compilation.hooks.finishModules.tap('third-party-notices', (modules) => {
          for (const m of modules) if (m.resource) files.add(m.resource)
        })
      return { plugins: [{ apply: (compiler) => compiler.hooks.compilation.tap('third-party-notices', collect) }] }
    },
    postBuild({ outDir }) {
      writeFileSync(path.join(outDir, NOTICES_FILE), renderNotices(files))
    },
  }
}

/** @type {import('@docusaurus/types').Config} */
export default {
  title: 'OSI Platform',
  tagline: 'Self-hosted OpenTofu platform',
  favicon: 'img/osi-mark.svg',
  // 공개 저장소의 GitHub Pages (gh-pages 브랜치). 릴리스 때 .gitea/workflows/release.yml 이 빌드해 올린다
  url: 'https://yun4010608-netizen.github.io',
  baseUrl: '/osi-platform/',
  trailingSlash: false,
  onBrokenLinks: 'throw',
  onDuplicateRoutes: 'throw',
  markdown: {
    // .md 는 CommonMark 로 읽는다 (docs 의 `<key>`, `{a,b}` 를 JSX 로 읽지 않게)
    format: 'detect',
    hooks: { onBrokenMarkdownLinks: 'throw' },
  },
  i18n: {
    defaultLocale: 'ko',
    locales: ['ko', 'en'],
    localeConfigs: {
      ko: { label: '한국어', htmlLang: 'ko' },
      en: { label: 'English', htmlLang: 'en' },
    },
  },
  stylesheets: [
    'https://fonts.googleapis.com/css2?family=Geist:wght@400;500;600;700&family=Geist+Mono:wght@400;500&family=Noto+Sans+KR:wght@400;500;600;700&display=swap',
  ],
  presets: [
    [
      'classic',
      {
        docs: {
          path: docsDir,
          routeBasePath: '/',
          sidebarPath: './sidebars.js',
          // 공개할 문서만 적는다. 새 문서는 여기 넣어야 사이트에 나온다.
          include: [
            'start/*.md',
            'guide/*.md',
            'comparison.md',
            'tool-choices.md',
            'licenses.md',
            'environments.md',
            'deployment-k8s.md',
            'database-migrations.md',
            'state-lock-access.md',
          ],
          beforeDefaultRemarkPlugins: [[repoLinks, { repo, docsDir }], stepStrip],
        },
        blog: false,
        theme: { customCss: './src/css/custom.css' },
      },
    ],
  ],
  plugins: [thirdPartyNotices],
  themes: [
    [
      '@easyops-cn/docusaurus-search-local',
      {
        hashed: true,
        language: ['ko', 'en'],
        docsRouteBasePath: '/',
        docsDir: docsDir,
        indexBlog: false,
        indexPages: false,
        searchBarShortcutKeymap: 'mod+k',
        highlightSearchTermsOnTargetPage: false,
      },
    ],
  ],
  themeConfig: {
    colorMode: { respectPrefersColorScheme: true },
    navbar: {
      style: 'dark',
      title: 'osi platform',
      logo: { src: 'img/osi-mark.svg', alt: 'OSI Platform', width: 28, height: 28 },
      items: [
        { type: 'docSidebar', sidebarId: 'start', label: '시작하기', position: 'left' },
        { type: 'docSidebar', sidebarId: 'guide', label: '가이드', position: 'left' },
        { type: 'docSidebar', sidebarId: 'reference', label: '참조', position: 'left' },
        { type: 'docSidebar', sidebarId: 'design', label: '설계 근거', position: 'left' },
        { type: 'search', position: 'right' },
        { type: 'localeDropdown', position: 'right' },
        { href: repo, label: 'GitHub', position: 'right' },
      ],
    },
    docs: { sidebar: { hideable: false } },
    tableOfContents: { minHeadingLevel: 2, maxHeadingLevel: 3 },
    footer: {
      style: 'dark',
      links: [{ label: '오픈소스 고지', to: 'pathname:///THIRD-PARTY-NOTICES.txt' }],
      copyright: 'OSI Platform · Apache-2.0 · 베타 v0.x',
    },
    prism: { theme: codeTheme, darkTheme: codeTheme, additionalLanguages: ['bash', 'hcl', 'rego', 'yaml'] },
  },
}
