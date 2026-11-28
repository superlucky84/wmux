# 배포 절차

DESIGN 14.1절의 절차다. 태그·GitHub Release 생성은 공개 행위라 사람이 정한 때만 한다.

## 새 버전 내기

1. `main`이 깨끗하고 검사가 통과하는지 확인한다: `go test -race ./...`, `make test vet`.
2. 태그를 만들고 올린다: `git tag v0.1.0 && git push origin v0.1.0`.
3. 그 태그에서 배포물을 만든다: `scripts/release.sh 0.1.0`. `dist/0.1.0/`에 arm64·amd64 묶음과 `checksums.txt`가 생기고, `Formula/wmux.rb`가 그 SHA-256으로 다시 써진다.
4. Release를 만든다: `gh release create v0.1.0 dist/0.1.0/*.tar.gz dist/0.1.0/checksums.txt --title v0.1.0 --notes "..."`.
5. formula를 커밋해 올린다: `git add Formula/wmux.rb && git commit -m "release: v0.1.0 formula" && git push`. tap은 `main`의 `Formula/wmux.rb`를 읽으므로 이 커밋이 올라가야 설치된다.
6. 깨끗한 환경에서 확인한다(Phase 8 M-20): `brew tap superlucky84/wmux https://github.com/superlucky84/wmux`, `brew install wmux`, `wmux version`, `brew test wmux`, `brew services start wmux`, `wmux setup`.

## 업데이트 확인

구버전을 설치한 상태에서 `brew upgrade wmux`, `brew services restart wmux`, `wmux daemon status`. 확인할 것(M-21): 관제탑·세션·별칭·대기열·기록이 그대로인지, 상태 폴더의 `backups/`에 이전 스키마의 DB가 생겼는지(스키마가 바뀐 경우), 재시작 뒤 모든 관제탑이 일시정지로 열리고 결과 불명 전달이 그대로인지, 실행 중이던 에이전트 CLI가 재시작되지 않았는지.

## 하지 않는 것

- 사용자 tmux·CLI 설정 파일 수정. 키는 `wmux keys install`이 실행 중인 tmux에만 등록하고, 항상 쓰려면 붙여 넣을 한 줄을 안내한다.
- 인증값 포함. formula·배포물·로그·DB에 인증값이 없다(`TestCredentialsNeverReachTheStateFolder`).
