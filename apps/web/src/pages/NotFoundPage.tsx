import { Link } from 'react-router-dom'

/** 없는 주소 (예전에는 빈 화면이었다) */
export default function NotFoundPage() {
  return (
    <section aria-labelledby="not-found-h" className="mx-auto flex max-w-md flex-col items-center gap-3 py-24 text-center">
      <p className="font-mono text-sm text-muted-foreground">404</p>
      <h1 id="not-found-h" className="text-[22px] font-semibold tracking-[-0.01em]">
        페이지를 찾을 수 없습니다
      </h1>
      <p className="text-[13px] text-muted-foreground">주소가 바뀌었거나 지워진 페이지입니다.</p>
      <Link to="/" className="text-sm font-medium underline underline-offset-4">
        개요로 가기
      </Link>
    </section>
  )
}
