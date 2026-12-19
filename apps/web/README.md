# OSI Platform - Web Frontend

OSI Platform의 프론트엔드 애플리케이션입니다. React 18+와 TypeScript로 구축되며, shadcn/ui + Radix UI + Tailwind CSS를 사용합니다.

## 📋 주요 기능

- Dashboard: Workspace 목록, 최근 Run 활동, 시스템 상태
- Workspace 관리: 생성, 설정, 변수 관리, Run 이력
- Run 실행 및 모니터링: Plan/Apply 실행, 실시간 로그 스트리밍
- Plan Visualizer: 인프라 변경 사항 시각화, 리소스 의존성 그래프
- 승인 워크플로우: Plan 검토 및 Apply 승인/거부
- 사용자 관리: 역할 기반 UI 렌더링, 팀 관리
- 다크/라이트 모드 테마 지원
- 데스크톱 및 태블릿 반응형 디자인

## 🛠️ 기술 스택

- React 18+
- TypeScript
- shadcn/ui + Radix UI (UI 컴포넌트)
- Tailwind CSS (스타일링)
- React Router (라우팅)
- Axios (API 클라이언트)
- WebSocket (실시간 로그 스트리밍)
- Server-Sent Events (상태 업데이트)
- Vite (빌드 도구)
- Jest + React Testing Library (테스트)
- fast-check (Property 테스트)

## 📦 컴포넌트 구조

```
src/
  components/
    Dashboard/
      WorkspaceList.tsx          # Workspace 그리드 뷰
      RecentRuns.tsx             # 최근 Run 활동
      SystemStatus.tsx           # 시스템 상태 표시
    Workspace/
      WorkspaceDetail.tsx        # Workspace 개요
      RunHistory.tsx             # Run 목록 (필터링)
      Variables.tsx              # 변수 관리
      Settings.tsx               # Workspace 설정
    Run/
      RunDetail.tsx              # Run 상태 및 출력
      PlanVisualizer.tsx         # 인프라 변경 시각화
      LogStream.tsx              # 실시간 로그 스트리밍
      ApprovalPanel.tsx          # 승인 워크플로우 UI
    Admin/
      UserManagement.tsx         # 사용자/역할 관리
      SystemSettings.tsx         # 플랫폼 설정
  services/
    api.ts                       # Axios API 클라이언트
    websocket.ts                 # WebSocket 로그 스트리밍
  hooks/
    useWorkspaces.ts             # Workspace 데이터 페칭
    useRuns.ts                   # Run 데이터 페칭
    useAuth.ts                   # 인증 상태
  contexts/
    AuthContext.tsx              # 전역 인증 상태
    ThemeContext.tsx             # 다크/라이트 모드
```

## 🔄 실시간 업데이트

- **WebSocket**: Run 실행 중 로그 스트리밍
- **Server-Sent Events (SSE)**: Run 상태 업데이트
- **Polling Fallback**: WebSocket 불가 시 5초 간격 폴링
- **Optimistic UI**: 사용자 액션에 대한 즉시 UI 반영

## 🚀 로컬 개발

### 사전 요구사항
- Node.js 18+
- npm 또는 yarn

### 설치 및 실행
```bash
npm install
cp .env.example .env

# 개발 서버 실행
npm run dev

# 테스트 실행
npm run test

# Property 테스트 실행
npm run test:properties

# 빌드
npm run build
```

### 환경 변수

| 변수 | 설명 | 기본값 |
|------|------|--------|
| `VITE_API_URL` | API Gateway URL | `http://localhost:8000` |
| `VITE_WS_URL` | WebSocket URL | `ws://localhost:8000` |

## 🧪 Correctness Properties

- **Property 27**: Plan Output Parsing
- **Property 28**: Resource Change Categorization
- **Property 29**: Dependency Graph Generation
- **Property 30**: Security-Sensitive Resource Highlighting
- **Property 31**: Plan Export to PDF
- **Property 102**: Real-Time Log Streaming
- **Property 103**: Auto-Refresh Status Updates

## 📦 프로젝트 구조

```
apps/web/
├── public/
├── src/
│   ├── components/          # UI 컴포넌트
│   ├── services/            # API/WebSocket 클라이언트
│   ├── hooks/               # Custom React Hooks
│   ├── contexts/            # React Context
│   ├── types/               # TypeScript 타입 정의
│   ├── utils/               # 유틸리티 함수
│   ├── App.tsx
│   └── main.tsx
├── tests/
│   ├── unit/
│   └── properties/
├── package.json
├── tsconfig.json
├── vite.config.ts
├── Dockerfile
└── README.md
```

## 🐳 Docker 빌드

```dockerfile
# Multi-stage build
FROM node:18-alpine AS build
WORKDIR /app
COPY package*.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM nginx:alpine
COPY --from=build /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
EXPOSE 80
```

## 🔗 관련 레포지토리

- [기존 docs 레포](../기존 docs 레포) - 중앙 문서
- [osi.gateway](../osi.gateway) - API Gateway (백엔드 진입점)
- [기존 infra 레포](../기존 infra 레포) - 인프라 설정
