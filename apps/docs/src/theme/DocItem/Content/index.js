import React from 'react'
import Content from '@theme-original/DocItem/Content'
import Translate from '@docusaurus/Translate'
import useDocusaurusContext from '@docusaurus/useDocusaurusContext'
import { useDoc } from '@docusaurus/plugin-content-docs/client'

// 번역 문서는 i18n/<locale>/ 에서 읽힌다. 거기 없으면 Docusaurus 가 한국어 원본을 그대로 보여 주므로, 그렇다고 알린다.
// front matter 에 `beta: true` 가 있으면 제목 앞에 베타 한계를 한 줄로 둔다.
export default function ContentWrapper(props) {
  const { metadata, frontMatter } = useDoc()
  const { i18n } = useDocusaurusContext()
  const untranslated = i18n.currentLocale !== i18n.defaultLocale && !metadata.source.startsWith('@site/i18n/')
  return (
    <>
      {frontMatter.beta && (
        <div className="osi-notice" role="note">
          <strong>
            <Translate id="osi.beta.title">Beta v0.x</Translate>
          </strong>{' '}
          <Translate id="osi.beta.body">
            Verified only with local Docker Compose and kind. EKS has not been verified, and you build the images yourself.
          </Translate>
        </div>
      )}
      {untranslated && (
        <div className="osi-notice" role="note">
          <Translate id="osi.untranslated">This page is not translated yet. You are reading the Korean original.</Translate>{' '}
          {/* 다른 언어 사이트라 SPA 이동이 아니라 페이지를 새로 연다 */}
          <a href={metadata.permalink.replace(`/${i18n.currentLocale}/`, '/')}>
            <Translate id="osi.untranslated.link">Open it on the Korean site</Translate>
          </a>
        </div>
      )}
      <Content {...props} />
    </>
  )
}
