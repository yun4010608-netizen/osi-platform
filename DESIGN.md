---
name: OSI Platform
description: 자체 호스팅 OpenTofu 플랫폼의 Control Plane 시각 언어 (웹 앱 Operate · 문서 사이트 Read)
colors:
  signal: "#C5F24A"
  signal-edge: "#9BC22A"
  signal-bg: "#F3FBDF"
  signal-bg-dark: "#1E2712"
  signal-edge-dark: "#5F7F1C"
  ink: "#12161C"
  ink-2: "#3D4553"
  ink-muted: "#5E6675"
  ground: "#F4F5F7"
  surface: "#FFFFFF"
  secondary: "#ECEEF1"
  table-head: "#F8F9FA"
  line: "#E3E6EB"
  line-soft: "#EDEFF2"
  line-input: "#D0D5DD"
  pending: "#DDE1E7"
  console: "#0E1116"
  rail: "#171B22"
  rail-active: "#1E242D"
  rail-line: "#262C36"
  rail-chip: "#2A313C"
  rail-text: "#AEB6C2"
  rail-dim: "#8F98A6"
  rail-label: "#7D8694"
  rail-bright: "#E8EBEF"
  info: "#1D4ED8"
  info-bg: "#E8EEFC"
  info-fg: "#173B9E"
  success: "#157A3C"
  success-bg: "#E5F4EA"
  success-dot: "#16A34A"
  warning: "#A75A06"
  warning-bg: "#FCF0E1"
  warning-fg: "#8A4A05"
  warning-dot: "#D97706"
  danger: "#B42318"
  danger-bg: "#FCEAE8"
  danger-line: "#E4B4AE"
  policy: "#6233C7"
  policy-bg: "#EFE9FC"
  neutral: "#4D5563"
  neutral-bg: "#ECEEF1"
  neutral-dot: "#8A93A1"
  danger-dark: "hsl(4.2 76.5% 50%)"
  focus-ring-dark: "hsl(224.3 76.3% 60%)"
  link-dark: "#8FB0FF"
  warning-fg-dark: "#F5C58A"
  info-fg-dark: "#B9CBFF"
  code-text: "#D7DCE3"
  code-string: "#A9C7FF"
  code-number: "#F2C894"
typography:
  display:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "40px"
    fontWeight: 600
    lineHeight: 1.2
    letterSpacing: "-0.03em"
  headline:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "28px"
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: "-0.02em"
  headline-docs:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "2.125rem"
    fontWeight: 700
    lineHeight: 1.3
    letterSpacing: "-0.025em"
  stat:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "30px"
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: "-0.02em"
    fontFeature: "tnum"
  title-docs:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "1.375rem"
    fontWeight: 700
    lineHeight: 1.3
    letterSpacing: "-0.015em"
  title:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "16px"
    fontWeight: 600
    lineHeight: 1.375
  body-docs:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "16px"
    fontWeight: 400
    lineHeight: 1.7
  body:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.5
  body-small:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "13px"
    fontWeight: 400
    lineHeight: 1.5
  label:
    fontFamily: "Geist, 'Noto Sans KR', system-ui, -apple-system, 'Apple SD Gothic Neo', sans-serif"
    fontSize: "12px"
    fontWeight: 600
    lineHeight: 1.5
  mono:
    fontFamily: "'Geist Mono', ui-monospace, SFMono-Regular, Menlo, monospace"
    fontSize: "12.5px"
    fontWeight: 400
    lineHeight: 1.75
rounded:
  rail: "3px"
  sm: "4px"
  md: "6px"
  badge: "6px"
  nav: "7px"
  lg: "8px"
  notice: "9px"
  inner: "10px"
  card: "12px"
  pill: "9999px"
spacing:
  rail-gap: "3px"
  xs: "4px"
  stage-gap: "6px"
  sm: "8px"
  md: "12px"
  lg: "16px"
  card: "20px"
  section: "28px"
  gutter: "32px"
  gutter-mobile: "16px"
components:
  button-primary:
    backgroundColor: "{colors.ink}"
    textColor: "{colors.surface}"
    typography: "{typography.body}"
    rounded: "{rounded.lg}"
    padding: "0 16px"
    height: "40px"
  button-primary-lg:
    backgroundColor: "{colors.ink}"
    textColor: "{colors.surface}"
    rounded: "{rounded.lg}"
    padding: "0 20px"
    height: "44px"
  button-outline:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    typography: "{typography.body}"
    rounded: "{rounded.lg}"
    padding: "0 16px"
    height: "40px"
  button-outline-hover:
    backgroundColor: "{colors.secondary}"
  button-destructive:
    backgroundColor: "{colors.danger}"
    textColor: "{colors.surface}"
    rounded: "{rounded.lg}"
    padding: "0 16px"
    height: "40px"
  button-danger-outline:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.danger}"
    rounded: "{rounded.lg}"
    padding: "0 16px"
    height: "40px"
  button-danger-outline-hover:
    backgroundColor: "{colors.danger-bg}"
  input:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    typography: "{typography.body}"
    rounded: "{rounded.lg}"
    padding: "8px 12px"
    height: "40px"
  status-pill-neutral:
    backgroundColor: "{colors.neutral-bg}"
    textColor: "{colors.neutral}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
  status-pill-info:
    backgroundColor: "{colors.info-bg}"
    textColor: "{colors.info}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
  status-pill-warning:
    backgroundColor: "{colors.warning-bg}"
    textColor: "{colors.warning}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
  status-pill-success:
    backgroundColor: "{colors.success-bg}"
    textColor: "{colors.success}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
  status-pill-policy:
    backgroundColor: "{colors.policy-bg}"
    textColor: "{colors.policy}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
  status-pill-danger:
    backgroundColor: "{colors.danger-bg}"
    textColor: "{colors.danger}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
  filter-chip:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    typography: "{typography.body-small}"
    rounded: "{rounded.pill}"
    padding: "0 12px"
    height: "34px"
  filter-chip-pressed:
    backgroundColor: "{colors.ink}"
    textColor: "{colors.surface}"
  card:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    rounded: "{rounded.card}"
    padding: "{spacing.card}"
  stat-card:
    backgroundColor: "{colors.surface}"
    typography: "{typography.stat}"
    rounded: "{rounded.inner}"
    padding: "16px 18px"
  stage-card-live:
    backgroundColor: "{colors.signal-bg}"
    textColor: "{colors.ink}"
    rounded: "{rounded.inner}"
    padding: "12px 14px"
  stage-card-done:
    backgroundColor: "{colors.table-head}"
    textColor: "{colors.ink}"
    rounded: "{rounded.inner}"
    padding: "12px 14px"
  approval-panel:
    backgroundColor: "{colors.signal-bg}"
    textColor: "{colors.ink}"
    rounded: "{rounded.card}"
    padding: "{spacing.card}"
  rail-segment:
    backgroundColor: "{colors.ink-2}"
    rounded: "{rounded.sm}"
    width: "14px"
    height: "4px"
  rail-segment-pending:
    backgroundColor: "{colors.pending}"
  stage-bar:
    backgroundColor: "{colors.ink-2}"
    rounded: "{rounded.rail}"
    height: "6px"
  sidebar:
    backgroundColor: "{colors.console}"
    textColor: "{colors.rail-text}"
    width: "240px"
  nav-item:
    textColor: "{colors.rail-text}"
    typography: "{typography.body}"
    rounded: "{rounded.nav}"
    padding: "0 10px"
    height: "38px"
  nav-item-active:
    backgroundColor: "{colors.rail-active}"
    textColor: "{colors.surface}"
  header:
    backgroundColor: "{colors.surface}"
    height: "68px"
    padding: "14px 32px"
  section-tab:
    textColor: "{colors.ink-muted}"
    typography: "{typography.body}"
    padding: "0 12px"
    height: "44px"
  section-tab-active:
    textColor: "{colors.ink}"
  switch-on:
    backgroundColor: "{colors.ink}"
    rounded: "{rounded.pill}"
    width: "44px"
    height: "26px"
  docs-navbar:
    backgroundColor: "{colors.console}"
    textColor: "{colors.rail-text}"
    height: "60px"
    padding: "0 28px"
  docs-notice:
    backgroundColor: "{colors.warning-bg}"
    textColor: "{colors.warning-fg}"
    rounded: "{rounded.notice}"
    padding: "12px 16px"
  code-block:
    backgroundColor: "{colors.console}"
    textColor: "{colors.code-text}"
    typography: "{typography.mono}"
    rounded: "{rounded.inner}"
    padding: "18px"
---

# Design System: OSI Platform

## Overview

**Creative North Star: "Control Plane"**

관제실 콘솔을 닮은 운영 도구다. 어두운 콘솔이 틀(웹 앱의 왼쪽 관제 레일, 문서 사이트의 위 머리띠)이 되고, 그 안의 밝은 면에서 일하고 읽는다. 액센트는 시그널 라임 하나뿐이다. 웹 앱(Operate: 워크스페이스, Run, 정책, 승인)과 공개 문서 사이트(Read)가 같은 팔레트, 같은 글꼴, 같은 단계 띠 문법을 쓴다. 문서 사이트는 앱의 콘솔을 그대로 가져온 다른 면일 뿐, 따로 꾸민 마케팅 사이트가 아니다.

화면을 끌고 가는 것은 장식이 아니라 상태다. 다섯 칸 Run 레일, 점과 이름이 붙은 상태 배지, 고정폭으로 찍힌 ID와 수치, 콘솔 바탕의 로그와 코드가 이 시스템의 얼굴이다. 라임은 "지금 볼 곳"에만 드물게 나온다(2026-10-24 사용자 확정). 그래서 라임이 보이면 사람은 거기를 본다. 밀도는 운영 도구답게 촘촘하다: 컨트롤 40px, 메뉴 38px, 본문 14px.

면은 평평하다. 깊이는 콘솔 → 바탕(ground) → 흰 면의 세 단 톤과 1px 선으로 나눈다. 다크 모드는 같은 콘솔 톤으로 작업 면까지 뒤집는다. UI 문구는 한국어이고, Geist 에 한글이 없어 Noto Sans KR 가 바로 뒤를 받는다. 확인된 거부: 알림에 굵은 왼쪽 선을 긋지 않는다(문서 방향 계약).

**Key Characteristics:**
- 어두운 콘솔 틀 안의 밝은 작업 면. 다크 모드는 콘솔 톤으로 뒤집힌다.
- 액센트는 시그널 라임 하나, 지금 볼 곳에만.
- Run 다섯 단계 띠가 앱과 문서를 잇는 시그니처다.
- 상태 색은 늘 점이나 기호, 한국어 이름과 함께 쓴다.
- 그림자 없는 평평한 면, 1px 선, 바깥일수록 둥근 반경(12 / 10 / 8 / 6 / 3).
- Geist + Noto Sans KR. 기계 값은 Geist Mono.

## Colors

잉크와 회색이 대부분을 차지하는 차가운 무채색 위에, 형광에 가까운 라임 하나와 뜻이 정해진 상태 색 여섯 벌이 놓인다.

원본: 이름 붙은 팔레트는 `apps/web/tailwind.config.ts`, shadcn 변수(라이트·다크 매핑)는 `apps/web/src/index.css`, 문서 사이트 사본은 `apps/docs/src/css/custom.css` 의 `--osi-*` 와 infima 변수, 코드 색은 `apps/docs/docusaurus.config.js` 의 `codeTheme`, 마크 색은 `apps/web/src/components/osi/OsiMark.tsx`.

### Primary
- **시그널 라임 Signal Lime** (#C5F24A): 지금 볼 곳. 진행 중이거나 사람을 기다리는 현재 단계(Run 상세 단계 카드, 로그인 소개 띠, 문서 튜토리얼 띠), 콘솔 위 현재 탭 밑줄(문서 머리띠 3px), 현재 메뉴 아이콘, 실시간 로그 점, 로그 프롬프트 `$`, 코드 키워드, 켜진 스위치 손잡이, OSI 마크 바탕.
- **라임 테두리 Signal Edge** (#9BC22A): 밝은 면에서 라임 면의 윤곽. 승인 패널 테두리(1.5px), 진행 단계 카드 링, 문서 띠 현재 칸 안쪽 1px.
- **연한 라임 Signal Wash** (#F3FBDF): 밝은 면의 승인 패널과 진행·대기 단계 카드 바탕. 글자는 잉크.
- **어두운 라임 면 / 테두리** (#1E2712 / #5F7F1C): 다크 모드에서 위 두 값을 대신한다.

### Neutral
- **잉크 Ink** (#12161C): 본문 글자, 기본 버튼, 눌린 필터 칩, 켜진 스위치 트랙, 문서 띠의 지난 칸.
- **잉크 2 Ink Secondary** (#3D4553): 보조 글자, 문서 요약 문단, 웹 레일의 지난 칸.
- **잉크 흐림 Muted** (#5E6675): 캡션과 설명. 밝은 면 위 글자의 최소값(`index.css` 주석: 캡션 최소값).
- **그라운드 Ground** (#F4F5F7): 웹 작업 면과 문서 읽기 면의 바탕.
- **흰 면 Surface** (#FFFFFF): 카드, 표, 상단 바, 입력, 문서 왼쪽 목록과 이전·다음 칸.
- **보조 면 Secondary** (#ECEEF1): 분절 탭 트레이, 보조 버튼, 인라인 코드 바탕. 같은 값이 `neutral-bg` 로 대기·취소 배지 바탕이 된다.
- **표 머리 Table Head** (#F8F9FA): 표 머리 줄, 끝난 단계 카드, 검색 필드 바탕.
- **선 Line** (#E3E6EB), **부드러운 선 Line Soft** (#EDEFF2), **입력 선 Input Line** (#D0D5DD): 면 사이 1px 경계, 표 안쪽 경계, 입력·테두리 버튼의 윤곽.
- **남은 칸 Pending** (#DDE1E7): 단계 띠의 아직 오지 않은 칸.

### Console
- **콘솔 Console** (#0E1116): 웹 관제 레일, 로그인 소개 면, 문서 머리띠와 바닥글, 코드 블록. 다크 모드의 바탕.
- **레일 Rail** (#171B22): 레일 위 조직 칸, 다크 모드의 카드와 상단 바.
- **레일 활성 Rail Active** (#1E242D): 현재 메뉴 칸, 다크 모드 보조 면.
- **레일 선 Rail Line** (#262C36), **레일 칩 Rail Chip** (#2A313C): 다크 모드 경계와 남은 칸, 조직·사용자 이니셜 칸.
- **레일 글자** Rail Text (#AEB6C2) · Dim (#8F98A6) · Label (#7D8694) · Bright (#E8EBEF): 콘솔 위 글자 네 단계. Bright 는 다크 모드 본문 글자다.

다크 모드 매핑(`index.css` 의 `.dark`): 바탕 Console, 카드 Rail, 보조 Rail Active, 경계 Rail Line, 본문 Rail Bright, 보조 글자 Rail Text, 위험 hsl(4.2 76.5% 50%), 포커스 링 hsl(224.3 76.3% 60%). 문서 사이트는 다크 모드에 링크·포커스 #8FB0FF, 경고 글자 #F5C58A, 안내 글자 #B9CBFF 와 반투명 상태 바탕을 따로 둔다.

### Status
원본: `apps/web/src/lib/run-status.ts` (이름·톤), `tailwind.config.ts` (값).
- **Info 파랑** (#1D4ED8, 바탕 #E8EEFC): 실행 중·적용 중. 링크와 포커스 링도 이 파랑이다.
- **Warning 호박** (#A75A06, 바탕 #FCF0E1, 점 #D97706, 글자 #8A4A05): 승인 대기, 리소스 변경(`~`), 베타·번역 없음 알림.
- **Success 초록** (#157A3C, 바탕 #E5F4EA, 점 #16A34A): 완료, 리소스 추가(`+`).
- **Danger 빨강** (#B42318, 바탕 #FCEAE8, 선 #E4B4AE): 실패, 삭제(`−`)와 교체(`±`), 되돌릴 수 없는 동작.
- **Policy 보라** (#6233C7, 바탕 #EFE9FC): 정책 차단.
- **Neutral 회색** (#4D5563, 바탕 #ECEEF1, 점 #8A93A1): 대기 중, 취소·폐기.

### Code
- **코드 글자** (#D7DCE3) 를 콘솔 바탕에 두고, 키워드는 라임, 문자열 (#A9C7FF), 숫자 (#F2C894), 주석은 Rail Label, 구두점은 Rail Text. 문서 사이트는 라이트·다크 모두 이 한 테마를 쓴다.

### Named Rules
**The Look-Here Rule.** 시그널 라임은 지금 볼 곳에만 쓴다: 진행 중이거나 사람을 기다리는 현재 단계, 승인 결정, 콘솔 위의 현재 탭과 현재 메뉴, 그리고 OSI 마크. 강조하고 싶다는 이유만으로 라임을 쓰지 않는다.

**The Lime-On-Dark Rule.** 라임을 글자·아이콘·선 색으로 쓰는 곳은 어두운 면(콘솔, 잉크) 위뿐이다. 밝은 면에서는 연한 라임 면과 라임 테두리로 쓰고, 그 안의 글자는 잉크로 둔다.

**The Dot-And-Label Rule.** 상태 색은 늘 점이나 기호, 한국어 이름과 함께 쓴다. 색만으로 상태를 가르지 않고 색의 뜻을 바꾸지 않는다: 파랑은 실행, 호박은 승인 대기와 변경, 초록은 완료와 추가, 빨강은 실패와 삭제, 보라는 정책 차단, 회색은 대기와 취소.

**The Ink Primary Rule.** 기본 버튼은 잉크다. 파랑은 실행 중 상태, 링크, 포커스 링에만 쓴다.

## Typography

**Display Font:** Geist (Noto Sans KR, system-ui, Apple SD Gothic Neo 순으로 대신)
**Body Font:** Geist (같은 대체 순서)
**Label/Mono Font:** Geist Mono (ui-monospace, SFMono-Regular, Menlo)

**Character:** 기하학적이고 건조한 Geist 에 한글은 Noto Sans KR 이 이어 붙는다. 무게로 위계를 만들고(제목 600~700, 본문 400, 이름표 500~600), 큰 제목만 자간을 조인다. 기계가 만든 값은 모두 Geist Mono 로 찍어 사람의 말과 갈라 둔다.

원본: `apps/web/tailwind.config.ts` (fontFamily), `apps/web/index.html` 과 `apps/docs/docusaurus.config.js` (Google Fonts: Geist 400–700, Geist Mono 400–600, Noto Sans KR 400–700), `apps/docs/src/css/custom.css` (문서 단계), 컴포넌트의 실제 크기.

### Hierarchy
- **Display** (600, 40px, 1.2, -0.03em): 로그인 소개 문장 하나뿐(`AuthShell.tsx`).
- **Headline** (600, 28px, 1.25, -0.02em): 웹 화면 제목(`PageHeader.tsx`). 화면마다 하나.
- **Headline Docs** (700, 2.125rem, 1.3, -0.025em, balance): 문서 H1. H2 는 Title Docs (700, 1.375rem, -0.015em, 위 여백 2.25rem), H3 는 1.125rem.
- **Stat** (600, 30px, 1.25, -0.02em, 고정폭 숫자): 개요 화면 지표 카드의 수.
- **Title** (600, 16px, 1.375): 카드·패널 제목, 승인 패널 제목. 대화 상자 제목은 18px.
- **Body** (400, 14px, 1.5): 웹 앱 기본 글자. 표, 폼, 메뉴, 버튼.
- **Body Docs** (400, 16px, 1.7, 본문 칼럼 최대 46rem): 문서 본문. 첫 요약 문단만 17px Ink 2.
- **Body Small** (400, 13px): 보조 글자. 경로 표시, 필터 칩, 지표 이름, 문서 표 머리·목차·단계 띠 이름.
- **Label** (600, 12px): 상태 배지, 단계 이름, 힌트. 이 시스템의 가장 작은 글자 단계다.
- **Mono** (400, 12.5px, 1.75): 로그 본문, 변경 수(`+2 ~1 −0`), Run ID, 버전, 경로. 문서 인라인 코드는 본문의 88%.

### Named Rules
**The Mono-For-Machines Rule.** Geist Mono 는 ID, 명령, 코드, 키, 버전, 개수와 시간 같은 기계 값에만 쓴다. 문장과 제목에는 쓰지 않는다. 표와 수치는 고정폭 숫자(tabular-nums)로 맞춘다.

**The Keep-All Rule.** 한국어 문장과 제목은 낱말 단위로 줄을 바꾼다(word-break: keep-all). 문서 사이트가 이 규칙을 따른다.

## Layout

**웹 앱 셸** (`AppLayout.tsx`, `Sidebar.tsx`, `Header.tsx`): 왼쪽 240px 콘솔 레일, 위 68px 흰 상단 바(아래 1px 선), 그 아래 스크롤되는 작업 면. 작업 면 내용은 최대 1280px, 좌우 여백 32px(768px 미만 16px), 위 28px, 아래 56px. 768px 미만에서 레일은 왼쪽에서 밀려 나오는 서랍이 되고 뒤에 반투명 검은 막이 깔린다. 하위 메뉴는 레일에 넣지 않고 화면 안 탭으로 둔다. 상단 바는 경로 · 검색(⌘K) · 테마 · 사용자 메뉴 순으로 줄을 바꿔 가며 쌓인다.

**화면 리듬** (`DashboardPage.tsx`, `PageHeader.tsx`): 제목 줄(제목 + 설명 왼쪽, 동작 버튼 오른쪽, 좁으면 줄바꿈) 아래로 구역 사이 28px. 카드 무리는 20px 간격, flex-wrap 에 기준 폭 300px 로 좁아지면 저절로 한 줄씩 쌓인다. 목록은 흰 카드 안의 표(머리 줄 40px, 행 사이 Line Soft)이고 행 위에 마우스를 올리면 표 머리 색이 옅게 깔린다. 간격은 4px 단위: 3(레일 칸), 6(단계 칸), 8, 12, 16, 20, 28, 32.

**로그인** (`AuthShell.tsx`): 1024px 이상에서 왼쪽 콘솔 소개 면(기준 520px)과 오른쪽 흰 폼 면(폼 최대 380px)으로 나뉘고, 그보다 좁으면 위아래로 쌓이며 소개 문장과 띠는 숨는다.

**문서 사이트** (`custom.css`, `docusaurus.config.js`): 위 60px 콘솔 머리띠(로고 · 네 갈래 탭 · 검색 · 언어 · GitHub), 왼쪽 272px 흰 목록(오른쪽 1px 선), 가운데 읽기 칼럼 최대 46rem, 오른쪽 "이 페이지" 목차(왼쪽 1px 선, 지금 읽는 곳은 잉크 선). 997px 미만에서는 탭이 왼쪽 서랍 메뉴로 들어간다. 튜토리얼 단계 띠는 머리띠 바로 아래에 붙어(sticky) 따라온다.

### Named Rules
**The Console Frame Rule.** 어두운 콘솔은 틀이고, 일하고 읽는 곳은 밝은 면이다. 웹은 왼쪽 레일, 문서는 위 머리띠가 틀이 된다. 콘솔 면에 올리는 내용은 코드와 로그뿐이다.

## Elevation & Depth

평평한 시스템이다. 깊이는 세 단의 톤(콘솔 → 그라운드 → 흰 면)과 1px 선으로 만든다. 카드, 표, 단계 카드, 승인 패널, 문서의 코드 블록과 알림 모두 그림자가 없다(`--ifm-global-shadow-lw: none`). 그림자는 화면 위로 뜨는 것에만 쓴다. 강조는 그림자 대신 테두리 두께(승인 패널 1.5px, 현재 단계 카드 안쪽 링 1.5px)와 바탕색으로 한다.

### Shadow Vocabulary
- **분절 탭 고른 칸** (`box-shadow: 0 1px 2px rgba(16,24,40,0.12)`): 회색 트레이 안의 흰 칸을 살짝 띄운다(`tabs.tsx`).
- **펼침 메뉴** (`box-shadow: 0 4px 6px -1px rgb(0 0 0 / 0.1), 0 2px 4px -2px rgb(0 0 0 / 0.1)`): 선택 상자 목록, 하위 메뉴.
- **겹쳐 뜨는 면** (`box-shadow: 0 10px 15px -3px rgb(0 0 0 / 0.1), 0 4px 6px -4px rgb(0 0 0 / 0.1)`): 대화 상자, 토스트, 드롭다운.
- **문서 현재 탭** (`box-shadow: inset 0 -3px 0 #C5F24A`): 그림자가 아니라 밑줄이다. 머리띠의 현재 탭에만.

### Named Rules
**The Flat Ledger Rule.** 쉬고 있는 면에는 그림자가 없다. 면은 1px 선과 톤 차이로만 나눈다. 그림자는 위로 뜨는 것(대화 상자, 메뉴, 토스트)과 분절 탭의 고른 칸에만 쓴다.

## Shapes

부드럽지만 둥글둥글하지는 않은 모서리다. 반경은 상자가 겹친 깊이를 따른다: 바깥 카드와 대화 상자 12px, 그 안의 지표 카드·단계 카드·문서 코드 블록과 표 10px, 알림과 분절 탭 트레이 9px, 컨트롤(버튼, 입력, 선택) 8px, 메뉴 칸과 분절 탭 칸 7px, 변경 칩과 조직 이니셜 칸 6px, 단계 막대 3px. 알약 모양은 상태 배지와 필터 칩, 스위치, 아바타 같은 둥근 것에만 쓴다. 선은 모두 1px 이고, 두께를 올리는 곳은 승인 패널과 현재 단계(1.5px), 밑줄 탭(2px, 문서 머리띠 3px)뿐이다.

OSI 마크(`OsiMark.tsx`)는 반경 7/28 인 둥근 네모 안에 길이가 6 · 10 · 14 로 늘어나는 끝이 둥근 막대 셋이 쌓인 모양이다(코드 · Plan · 인프라). 어두운 면에서는 라임 바탕에 콘솔 막대, 밝은 면에서는 잉크 바탕에 라임 막대. 차례로 쌓이는 막대가 단계 띠와 같은 생각을 담는다.

### Named Rules
**The Nesting Radius Rule.** 바깥 상자일수록 둥글다: 카드 12, 안쪽 상자 10, 컨트롤 8, 배지 6, 단계 막대 3. 알약 모양은 상태 배지와 칩에만 쓴다.

## Components

원본: `apps/web/src/components/ui/*` (shadcn 기반 컨트롤), `apps/web/src/components/osi/*` (시스템 고유 부품), `apps/web/src/components/run/*`, `apps/web/src/components/workspace/RunInlineDetail.tsx`, `apps/docs/src/components/StepStrip/*`, `apps/docs/src/theme/DocItem/Content/index.js`.

### Buttons
조용하고 단단하다. 잉크 버튼 하나가 화면의 행동을 정한다.
- **Shape:** 반경 8px, 높이 40px(작은 버튼 36px, 주요 동작 44px), 글자 14px 500.
- **Primary:** 잉크 바탕에 흰 글자. 마우스를 올리면 밝기 110%. 다크 모드에서는 Rail Bright 바탕에 잉크 글자로 뒤집힌다.
- **Outline:** 흰 바탕, 입력 선 테두리, 잉크 글자. 마우스를 올리면 보조 면.
- **Destructive:** 빨강 바탕, 흰 글자 600. 위험 영역과 확인 대화 상자에서만.
- **Danger outline:** 흰 바탕, 연한 빨강 선, 빨강 글자. 마우스를 올리면 연한 빨강 바탕. 되돌릴 수 없는 동작의 보조 버튼.
- **Ghost / Secondary:** 보조 면 바탕 또는 바탕 없음. 아이콘 버튼은 40×40(상단 바는 36×36).
- **Disabled:** 불투명도 50%, 누를 수 없음.

### Chips
- **상태 배지** (`RunStatusBadge.tsx`): 알약, 상태 바탕 + 상태 글자, 12px 600, 왼쪽에 6px 점. 이름은 `RUN_STATUS_META`: 대기 중 · 실행 중 · 승인 대기 · 적용 중 · 완료 · 정책 차단 · 실패 · 취소 · 폐기.
- **필터 칩** (`FilterChip.tsx`): 알약, 높이 34px, 13px 500. 꺼짐은 흰 바탕 + 입력 선, 눌림은 잉크로 꽉 채운다. 상태 점과 고정폭 개수가 붙는다.
- **변경 칩** (`ChangeCounts.tsx`): 반경 6px, 높이 28px, CLI 와 같은 기호(`+` 추가 초록, `~` 변경 호박, `−` 삭제 빨강, `±` 교체 빨강). 0 은 흐리게.

### Cards / Containers
- **Corner Style:** 카드 12px, 안쪽 지표 카드 10px.
- **Background:** 흰 면. 다크 모드는 Rail.
- **Shadow Strategy:** 없음 (Elevation & Depth 참고).
- **Border:** 1px Line.
- **Internal Padding:** 카드 20px, 지표 카드 16px × 18px.

### Inputs / Fields
- **Style:** 흰 바탕, 1px 입력 선, 반경 8px, 높이 40px, 안쪽 12px. 자리 글자는 Muted.
- **Focus:** 2px 파랑(Info) 링에 2px 간격. 전역 포커스는 2px 파랑 외곽선.
- **Error / Disabled:** 오류 문장은 폼 안에 빨강 글자로 둔다(`role="alert"`). 비활성은 불투명도 50%.
- **검색 필드** (상단 바): 표 머리 색 바탕, 돋보기 아이콘, 오른쪽 `⌘K` 키 표시(고정폭 11px, 흰 칸).
- **Switch** (`switch.tsx`): 44×26 알약. 켜짐은 잉크 트랙에 라임 손잡이, 꺼짐은 회색 트랙에 흰 손잡이.

### Navigation
- **관제 레일** (`Sidebar.tsx`): 콘솔 바탕 240px. 위에서부터 마크와 `osi` 글자(18px 700) + 고정폭 `platform`, 조직 칸(Rail 바탕, 라임 이니셜), 메뉴 무리(운영 · 거버넌스 · 관리), 아래에 플랫폼 상태 점과 계정 칸. 메뉴 칸은 높이 38px, 반경 7px, 14px 500. 현재 칸은 Rail Active 바탕에 흰 글자와 라임 아이콘, 마우스를 올리면 Rail 바탕.
- **상단 바** (`Header.tsx`): 흰 면, 높이 68px. 경로는 13px Muted 에 현재 이름만 잉크 500.
- **밑줄 탭** (`SectionTabs.tsx`): 높이 44px, 현재 탭은 잉크 2px 밑줄과 600. 링크라 주소를 나눌 수 있다.
- **분절 탭** (`tabs.tsx`): 보조 면 트레이(반경 9px, 안쪽 3px) 안에 32px 칸, 고른 칸은 흰 면 + 그림자.
- **문서 머리띠**: 콘솔 60px, 네 갈래 탭(시작하기 · 가이드 · 참조 · 설계 근거) 14px, 현재 탭은 흰 글자 600 과 라임 3px 밑줄, 밑줄은 150ms 로 나타난다. 왼쪽 목록의 현재 문서는 그라운드 칸에 잉크 600.

### Run Rail (시그니처)
Run 이 어디까지 왔는지 다섯 칸(대기 · Plan · 정책 · 승인 · Apply)으로 보여 주는 띠. 모든 화면이 `run-status.ts` 의 `railStages()` 하나로 칸 상태를 정한다.
- **작은 레일** (`RunRail.tsx`): 14×4px 칸 다섯 개, 간격 3px. 목록의 상태 배지 옆에 둔다. 장식이라 스크린 리더에 숨긴다.
- **단계 목록** (`RunStageList.tsx`): 6px 막대(반경 3px) 아래 단계 이름 12px 과 한 줄 설명. 간격 6px, 5칸 격자.
- **단계 카드** (`RunInlineDetail.tsx`): 반경 10px 칸 다섯 개. 지난 칸은 표 머리 색 바탕에 잉크 원 체크, 현재 칸은 1.5px 안쪽 링과 바탕(진행·대기면 라임, 끝났거나 막힌 Run 이면 상태 색), 남은 칸은 점선 테두리와 빈 원. 화면 읽기 프로그램에는 "(끝남) · (지금 단계) · (남음)" 을 읽어 준다.
- **로그인 소개 띠** (`AuthShell.tsx`): 콘솔 위에 같은 다섯 칸, 지난 칸 Rail Bright, 승인 칸 라임(글자도 라임), 남은 칸 Rail Chip.

### Approval Panel
사람의 결정을 기다리는 곳(`ApprovalPanel.tsx`). 연한 라임 바탕, 1.5px 라임 테두리, 반경 12px, 안쪽 20px. 왼쪽에 무엇이 바뀌는지(고정폭 `+ ~ −` 수, 지우는 리소스 목록, 다중 승인 현황), 오른쪽 240px 칸에 잉크 주요 버튼(44px)과 위험 테두리 버튼 "Plan 폐기". 삭제가 있으면 확인 체크를 해야 버튼이 열린다. 다크 모드는 어두운 라임 면과 테두리.

### Log & Code
- **실행 로그** (`LogStream.tsx`): 콘솔 계열 어두운 면, 반경 12px 카드, 고정폭 12.5px / 1.75. 줄 색은 CLI 출력을 따른다: `$` 프롬프트 라임, 추가 초록, 변경 호박, 삭제·오류 빨강, 주석 Rail Dim. 실시간이면 오른쪽 위에 라임 점과 "실시간".
- **문서 코드 블록**: 콘솔 바탕, 반경 10px, 안쪽 18px, 그림자 없음. 복사 버튼은 늘 보이는 불투명 칩이고, 흐르는 코드는 버튼 왼쪽에서 흐려진다. 강조 줄은 라임 12% 바탕.

### Docs Step Strip (시그니처)
튜토리얼 문서의 H2 를 칸으로 그리는 띠(`StepStrip/index.js`, front matter `steps: true`). Run 레일과 같은 문법: 지난 칸 잉크, 지금 칸 라임(안쪽 1px 라임 테두리, 이름 잉크 600), 남은 칸 Pending. 막대 5px(반경 3px), 칸 간격 6px, 이름 13px. 머리띠 아래에 붙어 따라오고, 단계 제목이 화면 위 150px 선을 지나면 현재 칸이 150ms `cubic-bezier(0.16, 1, 0.3, 1)` 로 옮겨 간다. 움직임을 줄이는 설정에서는 바로 바뀐다. 칸은 각 단계 제목으로 가는 링크다.

### Docs Notices
- **베타 · 번역 없음 알림** (`DocItem/Content/index.js`, `.osi-notice`): 호박 바탕 면 하나, 반경 9px, 안쪽 12 × 16px, 15px. 왼쪽 선이 없다. 제목 앞에 둔다.
- **Admonition**: 경고·주의는 같은 호박 면, 메모·정보·팁은 파랑 면(#E8EEFC 바탕, #173B9E 글자). 테두리와 그림자는 없다.

### Named Rules
**The Five-Stage Rule.** Run 의 진행은 어디서든 같은 다섯 칸(대기 · Plan · 정책 · 승인 · Apply)으로 그린다. 지난 칸은 잉크, 지금 칸은 라임(진행·대기 중) 또는 상태 색(끝났거나 막힌 Run), 남은 칸은 회색. 문서 튜토리얼 띠도 같은 문법을 쓴다.

**The Rail-Is-Decoration Rule.** 작은 레일은 스크린 리더에 숨기고 늘 상태 배지와 같이 둔다. 레일만으로 상태를 전하지 않는다.

**The One Primary Rule.** 한 화면에 기본(잉크) 버튼은 하나다. 위험 버튼은 위험 영역과 확인 대화 상자에서만 쓴다.

## Do's and Don'ts

### Do:
- **Do** 화면마다 기본 동작 하나만 잉크 버튼(높이 40px, 주요 동작 44px, 반경 8px)으로 두고, 나머지는 흰 바탕 테두리 버튼으로 둔다.
- **Do** Run 상태는 `RUN_STATUS_META` 의 이름과 톤으로만 보여 준다: 점 + 이름 배지, 그 옆에 작은 레일.
- **Do** 진행·대기 중인 현재 단계와 승인 패널은 밝은 면에서 연한 라임 바탕(#F3FBDF) + 라임 테두리(#9BC22A), 다크 모드에서 #1E2712 + #5F7F1C 로 칠하고, 글자는 잉크(전경색)로 둔다.
- **Do** 카드는 흰 면, 1px Line 테두리, 반경 12px, 안쪽 20px 로 그림자 없이 둔다.
- **Do** ID, 명령, 버전, 개수, 시간은 Geist Mono 와 고정폭 숫자로 쓴다.
- **Do** 코드와 로그는 콘솔 면에 두고, 라임은 프롬프트와 키워드에만 쓴다.
- **Do** 베타 한계와 번역 없음 같은 알림은 호박 바탕 면 하나(#FCF0E1 바탕, #8A4A05 글자)로 쓴다.
- **Do** 새 색이 필요하면 `apps/web/tailwind.config.ts` 에 이름을 붙여 넣고(문서 사이트는 `custom.css` 의 `--osi-*` 에 같은 값) 그 이름으로 쓴다.

### Don't:
- **Don't** 밝은 면에서 라임을 글자나 아이콘 색으로 쓰지 않는다.
- **Don't** 라임을 장식, 일반 강조, 링크, 성공 표시에 쓰지 않는다.
- **Don't** 상태를 색만으로 가르거나 상태 색에 다른 뜻을 얹지 않는다. 빨강은 실패, 삭제, 되돌릴 수 없는 동작에만 쓴다.
- **Don't** 기본 버튼을 파랑으로 만들지 않는다.
- **Don't** 알림, 인용, 선택된 행에 2px 이상의 왼쪽 강조 선을 긋지 않는다. 문서 목차의 1px 잉크 선은 괜찮다.
- **Don't** 쉬고 있는 카드, 표, 패널에 그림자를 주지 않는다.
- **Don't** 컴포넌트에 hex 값을 바로 쓰지 않는다.
- **Don't** 12px 보다 작은 글자를 새로 만들지 않는다.
