import Editor from '@monaco-editor/react'

interface RegoEditorProps {
  value: string
  onChange: (value: string) => void
  height?: number
}

/**
 * Rego 정책 코드 에디터 (Monaco).
 *
 * @monaco-editor/react 는 에디터 코어를 런타임에 CDN 으로 지연 로드한다
 * (별도 Vite 워커 설정 불필요). Rego 전용 문법 하이라이트는 v1 범위 밖이라
 * plaintext 모드로 두되, 라인번호/모노스페이스/미니맵 off 로 코드 편집 UX 를 제공한다.
 */
export function RegoEditor({ value, onChange, height = 320 }: RegoEditorProps) {
  return (
    <div className="overflow-hidden rounded-md border">
      <Editor
        height={height}
        defaultLanguage="plaintext"
        language="plaintext"
        theme="vs-dark"
        value={value}
        onChange={(v) => onChange(v ?? '')}
        loading={
          <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
            에디터 로딩 중...
          </div>
        }
        options={{
          minimap: { enabled: false },
          fontSize: 13,
          lineNumbers: 'on',
          scrollBeyondLastLine: false,
          wordWrap: 'on',
          tabSize: 2,
          automaticLayout: true,
        }}
      />
    </div>
  )
}
