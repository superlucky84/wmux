# 메인 에이전트 나중에 고르기 구현 계획

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md), [DESIGN.md](DESIGN.md), [MANUAL_TEST_CHECKLIST.md](MANUAL_TEST_CHECKLIST.md)
- 상위 계획: [전체 구현 계획](../IMPLEMENT.md)
- 기준 커밋: `3d57d73` (`main`)

## Phase 1 — 메인 고르기와 경고: done

Refs: RQ-56, DC-63, M-47

- [x] `Service.SetMain`과 `tower.set_main`(`TestSetMainOnlyFillsATowerWithoutOne`).
- [x] `wmux tower main`, `tower list`·`daemon status`의 메인 표시(`TestTowerMainChosenLaterThroughCLI`).
- [x] 선택 부품을 `mainChooser`로 분리하고 `/main` 화면·머리줄 경고·팔레트·목록 표시 추가(`TestTowerWithoutMainWarnsAndPicksOne`, `TestMainChooserEscKeepsTheTowerAsItWas`).
- [x] 확인(2026-12-23, 별도 상태 폴더, 개발 빌드): 새 상태 폴더의 `기본` 관제탑이 너비 130·46에서 경고를 보였고, `wmux tower main claude --model opus`로 정한 뒤 머리줄이 바뀌었다. 이때 Claude에 없는 모델 이름도 저장되고 고칠 수 없던 문제를 찾아 같은 서비스의 모델 바꾸기를 허용했다.

기준 검증: `go vet ./...`, `go test -race ./...`.
