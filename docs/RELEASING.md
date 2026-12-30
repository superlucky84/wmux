# 배포 절차

DESIGN 14.1절의 절차다. 태그 푸시는 공개 행위라 사람이 정한 때만 한다.

macOS 아카이브에서 `wmux` 옆에 `wmux-duo`가 있는지, Homebrew 설치에서는 `libexec/wmux-duo`가 실행 가능한지 확인한다. 일반 관제탑과 이벤트 데모를 각각 열어 본다.

formula는 사용자의 공개 tap [`superlucky84/homebrew-tap`](https://github.com/superlucky84/homebrew-tap)의 `Formula/wmux.rb`에 있다(같은 tap에 portwatch cask가 있다). 배포 파일은 이 저장소의 Release에 둔다. 사용자는 `brew install superlucky84/tap/wmux`로 설치한다.

평소의 코드 수정은 이 저장소에만 커밋한다. tap은 새 버전을 낼 때만 바뀌고, 그것도 워크플로가 한다.

## 새 버전 내기 (자동)

1. `main`이 깨끗하고 검사가 통과하는지 확인한다: `go test -race ./...`, `make test vet`.
2. 태그를 만들고 올린다: `git tag -a v0.1.1 -m "wmux 0.1.1" && git push origin v0.1.1`.
3. [Release 워크플로](../.github/workflows/release.yml)가 macOS 실행기에서 한다: go1.27.4·tmux 설치, `go vet`, `go test -race`, `scripts/release.sh`, 배포물 확인(버전·go1.27.4·칩), artifact, 이 저장소의 Release(0.x는 사전 공개), tap의 `Formula/wmux.rb` 커밋(`wmux 0.1.1`).
4. 확인한다: `brew update && brew upgrade wmux`(설치돼 있으면) 또는 `brew install superlucky84/tap/wmux`, `wmux version`, `brew test wmux`, `wmux notify status`(데스크톱 알림 방식이 `libexec/wmux-notifier.app`인지), `wmux notify test`.

준비: 이 저장소에 `TAP_TOKEN` 시크릿(homebrew-tap에 쓸 수 있는 토큰, portwatch와 같은 값이어도 된다)이 있어야 한다: `gh secret set TAP_TOKEN -R superlucky84/wmux`. 없으면 Release까지만 만들고 tap 단계에서 실패하며, 아래 수동 절차로 마저 한다.

리허설: Actions 화면에서 Release 워크플로를 수동 실행(`workflow_dispatch`)하면 버전 0.0.0으로 검사·빌드·artifact까지만 하고 아무것도 공개하지 않는다.

## 수동 절차 (워크플로를 쓸 수 없을 때)

1. 태그에서 `scripts/release.sh 0.1.1` → `dist/0.1.1/`에 묶음 두 개, `checksums.txt`, `wmux.rb`. 묶음마다 `wmux-notifier.app`(macOS 알림 앱, universal, ad hoc 서명)이 들어가므로 Xcode의 `swiftc`가 필요하다(`scripts/build-notifier.sh`).
2. `gh release create v0.1.1 dist/0.1.1/*.tar.gz dist/0.1.1/checksums.txt --title "wmux 0.1.1" --prerelease --notes "..."`.
3. tap 저장소를 받아 `dist/0.1.1/wmux.rb`를 `Formula/wmux.rb`로 복사해 커밋·푸시한다(`wmux 0.1.1`).

## 업데이트 확인

구버전을 설치한 상태에서 `brew upgrade wmux`, `brew services restart wmux`, `wmux daemon status`. 확인할 것(M-21): 관제탑·세션·별칭·대기열·기록이 그대로인지, 상태 폴더의 `backups/`에 이전 스키마의 DB가 생겼는지(스키마가 바뀐 경우), 재시작 뒤 모든 관제탑이 일시정지로 열리고 결과 불명 전달이 그대로인지, 실행 중이던 에이전트 CLI가 재시작되지 않았는지.

## 하지 않는 것

- 사용자 tmux·CLI 설정 파일 수정. 키는 `wmux keys install`이 실행 중인 tmux에만 등록하고, 항상 쓰려면 붙여 넣을 한 줄을 안내한다.
- 인증값 포함. formula·배포물·로그·DB에 인증값이 없다(`TestCredentialsNeverReachTheStateFolder`). `TAP_TOKEN`은 Actions 시크릿으로만 쓴다.
