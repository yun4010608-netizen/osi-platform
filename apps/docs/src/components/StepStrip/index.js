import React, { useEffect, useState } from 'react'
import clsx from 'clsx'
import { translate } from '@docusaurus/Translate'
import { useDoc } from '@docusaurus/plugin-content-docs/client'
import styles from './styles.module.css'

// 튜토리얼의 h2 를 단계로 그린다. 웹 앱의 Run 단계 띠와 같은 문법: 지난 단계는 잉크, 지금은 라임, 남은 단계는 회색.
// 읽는 위치(머리띠와 띠 바로 아래 선)를 지난 마지막 h2 가 지금 단계다.
export default function StepStrip() {
  const { frontMatter, toc } = useDoc()
  const steps = toc.filter((item) => item.level === 2)
  const [current, setCurrent] = useState(0)

  useEffect(() => {
    if (!frontMatter.steps) return undefined
    const headings = steps.map((s) => document.getElementById(s.id)).filter(Boolean)
    let frame = 0
    const update = () => {
      frame = 0
      const line = 150
      let index = 0
      headings.forEach((el, i) => {
        if (el.getBoundingClientRect().top <= line) index = i
      })
      // 끝까지 내리면 마지막 단계
      if (window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2) index = headings.length - 1
      setCurrent(index)
    }
    const onScroll = () => {
      if (!frame) frame = requestAnimationFrame(update)
    }
    update()
    window.addEventListener('scroll', onScroll, { passive: true })
    window.addEventListener('resize', onScroll)
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('scroll', onScroll)
      window.removeEventListener('resize', onScroll)
    }
  }, [frontMatter.steps, toc])

  if (!frontMatter.steps || steps.length < 2) return null
  return (
    <nav className={styles.strip} aria-label={translate({ id: 'osi.steps.label', message: '진행 단계' })}>
      <ol style={{ gridTemplateColumns: `repeat(${steps.length}, minmax(0, 1fr))` }}>
        {steps.map((step, i) => (
          <li key={step.id} className={clsx(i < current && styles.done, i === current && styles.current)}>
            <a
              href={`#${step.id}`}
              aria-current={i === current ? 'step' : undefined}
              dangerouslySetInnerHTML={{ __html: step.value }}
            />
          </li>
        ))}
      </ol>
    </nav>
  )
}
