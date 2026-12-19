import { usePlatformHealth } from '@/hooks/usePlatformHealth'
import { cn } from '@/lib/utils'

/** 플랫폼 상태: gateway 가 확인한 내부 서비스별 상태. 받지 못하면 그 사실을 보여 준다. */
export function PlatformHealthCard() {
  const health = usePlatformHealth()
  return (
    <section aria-labelledby="health" className="flex flex-col gap-3 rounded-card border bg-card px-5 py-[18px]">
      <div className="flex items-center justify-between">
        <h2 id="health" className="text-base font-semibold">플랫폼 상태</h2>
        {health && (
          <span className="text-xs text-muted-foreground">
            {health.checkedAt.toLocaleTimeString('ko-KR', { hour: '2-digit', minute: '2-digit' })} 확인
          </span>
        )}
      </div>
      {health ? (
        <ul className="grid grid-cols-2 gap-x-4 gap-y-2.5 text-[13px]">
          {health.services.map((service) => (
            <li key={service.key} className="flex items-center gap-2">
              <span
                aria-hidden="true"
                className={cn('h-2 w-2 flex-none rounded-full', service.ok ? 'bg-success-dot' : 'bg-danger')}
              />
              {service.label}
              {!service.ok && <span className="sr-only">(이상)</span>}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-[13px] text-muted-foreground">상태를 불러오지 못했습니다.</p>
      )}
    </section>
  )
}
