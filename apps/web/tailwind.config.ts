import type { Config } from 'tailwindcss'

/**
 * OSI 디자인 토큰. 원본: Claude Design 캔버스 "디자인 시스템 · Foundations".
 * shadcn 변수(index.css)와 함께, 화면에서 직접 쓰는 팔레트를 이름으로 둔다.
 */
const config: Config = {
  darkMode: ['class'],
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      fontFamily: {
        sans: ['Geist', '"Noto Sans KR"', 'system-ui', '-apple-system', '"Apple SD Gothic Neo"', 'sans-serif'],
        mono: ['"Geist Mono"', 'ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
      },
      colors: {
        border: 'hsl(var(--border))',
        input: 'hsl(var(--input))',
        ring: 'hsl(var(--ring))',
        background: 'hsl(var(--background))',
        foreground: 'hsl(var(--foreground))',
        primary: {
          DEFAULT: 'hsl(var(--primary))',
          foreground: 'hsl(var(--primary-foreground))',
        },
        secondary: {
          DEFAULT: 'hsl(var(--secondary))',
          foreground: 'hsl(var(--secondary-foreground))',
        },
        destructive: {
          DEFAULT: 'hsl(var(--destructive))',
          foreground: 'hsl(var(--destructive-foreground))',
        },
        muted: {
          DEFAULT: 'hsl(var(--muted))',
          foreground: 'hsl(var(--muted-foreground))',
        },
        accent: {
          DEFAULT: 'hsl(var(--accent))',
          foreground: 'hsl(var(--accent-foreground))',
        },
        popover: {
          DEFAULT: 'hsl(var(--popover))',
          foreground: 'hsl(var(--popover-foreground))',
        },
        card: {
          DEFAULT: 'hsl(var(--card))',
          foreground: 'hsl(var(--card-foreground))',
        },
        // 관제 레일(사이드바)과 어두운 면
        console: '#0E1116',
        rail: {
          DEFAULT: '#171B22',
          line: '#262C36',
          active: '#1E242D',
          chip: '#2A313C',
          text: '#AEB6C2',
          dim: '#8F98A6',
          label: '#7D8694',
          bright: '#E8EBEF',
        },
        ink: {
          DEFAULT: '#12161C',
          2: '#3D4553',
          muted: '#5E6675',
        },
        line: {
          DEFAULT: '#E3E6EB',
          soft: '#EDEFF2',
          input: '#D0D5DD',
        },
        ground: '#F4F5F7',
        // 시그널 라임: 지금 볼 곳(진행·대기 중인 단계, 승인 결정)에만 쓴다. 글자 색으로는 어두운 면 위에서만.
        signal: { DEFAULT: '#C5F24A', edge: '#9BC22A', bg: '#F3FBDF', 'bg-dark': '#1E2712', 'edge-dark': '#5F7F1C' },
        // 상태 색. 늘 점이나 기호와 함께 쓴다 (색만으로 구분하지 않는다).
        info: { DEFAULT: '#1D4ED8', bg: '#E8EEFC', fg: '#173B9E' },
        success: { DEFAULT: '#157A3C', bg: '#E5F4EA', fg: '#11602F', dot: '#16A34A' },
        warning: { DEFAULT: '#A75A06', bg: '#FCF0E1', fg: '#8A4A05', dot: '#D97706' },
        danger: { DEFAULT: '#B42318', bg: '#FCEAE8', fg: '#8E1C13', line: '#E4B4AE' },
        policy: { DEFAULT: '#6233C7', bg: '#EFE9FC', fg: '#4B2599' },
        neutral: { DEFAULT: '#4D5563', bg: '#ECEEF1', dot: '#8A93A1' },
        pending: '#DDE1E7',
      },
      borderRadius: {
        lg: 'var(--radius)',
        md: 'calc(var(--radius) - 2px)',
        sm: 'calc(var(--radius) - 4px)',
        badge: '6px',
        inner: '10px',
        card: '12px',
      },
      maxWidth: {
        content: '1280px',
      },
    },
  },
  plugins: [],
}

export default config
