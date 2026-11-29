<div align="center">

<img src="docs/images/logo.svg" width="88" alt="topo-impact 로고">

# topo-impact

**Kubernetes 리소스가 왜 연결됐는지 보여 주고, 바꾸기 전에 무엇이 깨지는지 알려 줍니다.**

[![Go](https://img.shields.io/badge/Go-1.27.4+-00ADD8?logo=go&logoColor=white)](go.mod)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-tested%201.35-326CE5?logo=kubernetes&logoColor=white)](docs/architecture.md#performance-measured)
[![Status](https://img.shields.io/badge/status-alpha-orange)](#로드맵)
[![CI](https://github.com/spro1/kubectl-topo-impact/actions/workflows/ci.yml/badge.svg)](.github/workflows/ci.yml)
[![Read-only](https://img.shields.io/badge/cluster%20access-read--only-2ea44f)](docs/security.md)
[![i18n](https://img.shields.io/badge/lang-English%20%7C%20%ED%95%9C%EA%B5%AD%EC%96%B4-8A2BE2)](README.md)

[기능](#기능) ·
[설치](#설치) ·
[빠른 시작](#빠른-시작) ·
[사용 가이드](#사용-가이드) ·
[문서](#문서) ·
[English](README.md)

<img src="docs/images/universe-ko.jpg" alt="topo-impact 클러스터 우주 화면" width="100%">

</div>

---

## 왜 topo-impact인가?

Kubernetes 리소스 관계를 그림으로 보여 주는 도구는 많습니다. 하지만 ConfigMap을 지우거나 노드를
drain하기 직전에 필요한 것은 그림이 아니라 답입니다. **어떤 필드** 때문에 연결됐는지, **실제로 무엇이
깨지는지**, 그리고 **도구가 보지 못한 것은 무엇인지** 알아야 합니다.

topo-impact는 터미널, CI, 로컬 웹 대시보드에서 이 질문에 답합니다.

## 기능

| | |
|---|---|
| 🔎 **모든 엣지에 근거** | 관계마다 어떤 필드에서 나왔는지(`spec.template.spec.containers[0].envFrom[0].configMapRef`), 정확한 참조인지 selector로 계산한 것인지, 대상이 실제로 있는지를 기록합니다. |
| 💥 **영향 분석** | *삭제되면 / 변경되면 / 중단되면?* 영향받는 리소스를 심각도(중단, 저하, 조치 필요, 정보), 이유, 경로와 함께 보여 줍니다. Service 엔드포인트 정족수, PDB 허용치, PV 회수 정책까지 반영합니다. |
| 🩺 **깨진 참조 검사** | 없는 ConfigMap·Secret·Service·IngressClass·ServiceAccount, ReferenceGrant가 없는 Gateway API 참조, ready 엔드포인트가 없는 Service를 찾습니다. CI용 종료 코드를 돌려줍니다. |
| 📄 **매니페스트 검사** | 적용 전 YAML에 `-f`를 지정하면 클러스터 없이도 검사합니다. |
| 🌌 **클러스터를 하나의 우주로** | 클러스터 전체에서 시작합니다. 네임스페이스는 리소스 수만큼 크고 상태에 따라 색이 바뀌며 회전하는 은하, 네임스페이스를 넘는 참조는 은하 사이 항로, 클러스터 노드는 중심의 코어입니다. 은하를 클릭하면 안으로 날아 들어갑니다. |
| 🖥️ **모니터링 스타일 대시보드** | KPI 차트, 네임스페이스를 은하로 그리는 **우주** 화면, 앱마다 하나의 태양계로 그리는 **태양계** 뷰(쿠버네티스식 7각형 배지, 장애 앱은 빨간 발광, 겹치지 않는 이름표, 요청 경로를 따라 흐르는 입자), 구조를 정확히 보는 **흐름**(레인) 뷰, 호버 카드, 미니맵, 준비 상태 링, 원클릭 영향 분석과 영향 범위 자동 확대, 다크·라이트 테마. 오프라인 단일 HTML로도 내보냅니다. |
| 🔐 **기본이 안전** | 읽기 전용, 로컬 전용 서버, 텔레메트리·CDN 없음, **Secret 권한 불필요**. 조회 권한이 없는 리소스는 깨짐이 아니라 *권한 없음*으로 표시합니다. |
| 🌐 **English / 한국어** | CLI, 메시지, UI 모두 두 언어를 지원합니다. 스크립트용 코드는 언어와 관계없이 그대로입니다. |
| 📦 **정적 바이너리 하나** | 약 26MB, CGO 없음, UI 내장. kubectl 플러그인으로 동작합니다. |

### 이해하는 관계

소유 관계(모든 종류) · Service → Pod(selector) · Service → EndpointSlice → Pod ·
Ingress → Service / TLS Secret / IngressClass · Gateway API(GatewayClass, Gateway, HTTPRoute,
ReferenceGrant) · ConfigMap / Secret / ServiceAccount 참조(env, envFrom, volume, projected,
imagePullSecrets) · PVC → PV → StorageClass · StatefulSet claim · HPA → 워크로드 · PDB → Pod ·
Pod → Node.
→ [전체 관계 목록](docs/relations.md)

## 설치

### 요구 사항

- 빌드용 Go **1.27.4 이상** (낮은 버전은 1.27.4를 자동으로 내려받습니다. 보안 수정이 포함된 버전입니다)
- 클러스터에 대한 `kubectl` 접근 (또는 매니페스트 파일만)
- 위 리소스에 대한 읽기 권한. [권한 설정](#권한-설정) 참고

### krew로 설치

이 저장소가 직접 [krew 인덱스](https://krew.sigs.k8s.io/docs/user-guide/custom-indexes/)를 제공합니다
([`plugins/topo-impact.yaml`](plugins/topo-impact.yaml), 릴리스마다 자동 갱신):

```sh
kubectl krew index add topo-impact https://github.com/spro1/kubectl-topo-impact.git
kubectl krew install topo-impact/topo-impact
kubectl topo-impact version
# 업데이트: kubectl krew upgrade
```

### 방법 1: 실행 파일 내려받기 (Go 불필요)

[최신 릴리스](https://github.com/spro1/kubectl-topo-impact/releases/latest)에서 OS(`darwin`, `linux`)와
아키텍처(`amd64`, `arm64`)에 맞는 파일을 받습니다.

```sh
VERSION=0.3.0 OS=darwin ARCH=arm64
curl -fsSLO https://github.com/spro1/kubectl-topo-impact/releases/download/v$VERSION/kubectl-topo_impact_${VERSION}_${OS}_${ARCH}.tar.gz
tar -xzf kubectl-topo_impact_${VERSION}_${OS}_${ARCH}.tar.gz
sudo install kubectl-topo_impact_${VERSION}_${OS}_${ARCH}/kubectl-topo_impact /usr/local/bin/
kubectl topo-impact version
```

Windows는 `windows_amd64.zip`을 받아 `kubectl-topo_impact.exe`를 `PATH`에 두세요.
모든 파일의 SHA-256은 `checksums.txt`에 있습니다.

### 방법 2: 소스에서 빌드

```sh
git clone https://github.com/spro1/kubectl-topo-impact.git
cd kubectl-topo-impact
make install                 # bin/kubectl-topo_impact 빌드 후 /usr/local/bin에 설치
# 또는: make install PREFIX=$HOME/.local
```

### 방법 3: `go install`

```sh
go install github.com/spro1/kubectl-topo-impact/cmd/kubectl-topo_impact@latest
```

### 방법 4: Helm으로 클러스터에 설치

```sh
helm install topo-impact oci://ghcr.io/spro1/charts/topo-impact -n kube-topology-viewer --create-namespace
kubectl -n kube-topology-viewer port-forward deploy/topo-impact 7070
# http://127.0.0.1:7070 접속
```

차트는 읽기 전용 Pod 하나(distroless, non-root, 읽기 전용 루트 파일시스템)를 전용 ServiceAccount와
읽기 전용 ClusterRole로 실행합니다. UI에 로그인이 없으므로 Pod 안의 127.0.0.1에서만 열리고 Service나
Ingress를 만들지 않습니다. 그 네임스페이스에서 `port-forward` 권한이 있는 사람만 볼 수 있습니다.
설정값은 [`deploy/helm/topo-impact`](deploy/helm/topo-impact/README.md)를 보세요. `v*` 태그를 푸시하면
이미지와 차트가 GHCR에 게시됩니다.

### 방법 5: Headlamp에서 사용

[Headlamp 플러그인](headlamp-plugin/README.md)은 [Headlamp](https://headlamp.dev)의 모든 리소스 화면에
영향 분석을, 사이드바에 깨진 참조 목록을 추가합니다. 같은 분석을 브라우저에서 내 권한으로 실행합니다.
Headlamp의 **Plugin Catalog**에서 *topo-impact*로 찾아 설치합니다.

### kubectl 플러그인으로 사용

`PATH`에 있는 `kubectl-topo_impact` 실행 파일은 자동으로 `kubectl topo-impact`가 됩니다.

```sh
kubectl plugin list | grep topo     # → /usr/local/bin/kubectl-topo_impact
kubectl topo-impact version
```

<details>
<summary><b>제거</b></summary>

```sh
make uninstall          # 또는: rm "$(command -v kubectl-topo_impact)"
kubectl krew uninstall topo-impact   # krew로 설치한 경우
```
</details>

## 빠른 시작

```sh
export KUBECTL_TOPO_LANG=ko                 # 한국어 출력 (기본은 영어)

# 0. 클러스터가 없다면 가상의 데모 클러스터로 체험
kubectl topo-impact serve -f examples/demo/ --open

# 1. 대시보드 열기: 클러스터 전체를 우주로 → http://127.0.0.1:7070
kubectl topo-impact serve -n production --open

# 2. 바꾸기 전에 영향 확인
kubectl topo-impact impact configmap/api-config -n production --action change

# 3. 깨진 참조 찾기 (있으면 exit 1)
kubectl topo-impact check -A
```

## 사용 가이드

### 브라우저에서 탐색

```sh
kubectl topo-impact serve -n production --open        # 포트 변경: --port 8080
```

리소스를 클릭하면 관계와 근거가, 더블클릭하면 해당 리소스 중심의 포커스 보기가 나옵니다.
**만약… 삭제되면 / 변경되면 / 중단되면** 버튼으로 영향 범위를 확인합니다. `/` 검색, `F` 화면 맞춤,
`Esc` 이전 단계. 자세한 내용은 [docs/web-ui.md](docs/web-ui.md)에 있습니다.

### 영향 분석

```sh
kubectl topo-impact impact deploy/api -n production --action delete
kubectl topo-impact impact node/worker-1 --action unavailable
kubectl topo-impact impact secret/db-credentials -n production --action change -o json
```

규칙이 없는 의존 리소스는 안전한 것으로 처리하지 않고 **분석하지 않음**으로 표시합니다.
규칙과 심각도는 [docs/impact-analysis.md](docs/impact-analysis.md)에 있습니다.

### 깨진 참조 검사

```sh
kubectl topo-impact check -n production
kubectl topo-impact check -A --secrets=metadata     # 참조된 Secret의 존재 여부까지 확인
kubectl topo-impact check -f ./k8s/                 # kubectl apply 전 매니페스트 검사
```

```text
$ kubectl topo-impact check -f pkg/topo/testdata/fixture.yaml --lang ko
DANGLING       Deployment/production/worker  REFERENCES ConfigMap/missing-config 없음  [spec.template.spec.volumes[1].configMap]
NOT-PERMITTED  HTTPRoute/production/web  ROUTES_TO Service/shared: shared namespace에 이 참조를 허용하는 ReferenceGrant가 없음  [spec.rules[0].backendRefs[1]]
NO-BACKENDS    Service/production/orphan  selector와 일치하는 Pod가 없음  [spec.selector]
문제 3건, 미검증 참조 4건 (권한 없음 또는 미수집)
```

CI 예시:

```yaml
- name: Kubernetes 매니페스트 검사
  run: kubectl-topo_impact check -f deploy/
```

### 내보내기

```sh
kubectl topo-impact scan -n production -o json   > topo.json      # 안정 스키마 v1alpha1
kubectl topo-impact scan -n production -o mermaid                  # Markdown에 붙여 넣기
kubectl topo-impact graph deploy/api -n production --depth 2 -o dot | dot -Tsvg > api.svg
kubectl topo-impact scan -n production -o html --output topo.html # 오프라인 대시보드 단일 파일
```

### 언어

```sh
kubectl topo-impact check --lang ko
export KUBECTL_TOPO_LANG=ko         # 모든 명령의 기본값
```

대시보드에는 EN / 한국어 전환 버튼이 있습니다. 코드(`OUTAGE`, `DANGLING`), 관계 이름, JSON 키는 어떤 언어에서도 영어로 유지됩니다.

### 명령 요약

| 명령 | 설명 |
|---|---|
| `serve [--port 7070] [--open]` | 127.0.0.1에서 웹 대시보드 |
| `scan [-o json\|dot\|mermaid\|html]` | 전체 그래프 |
| `graph KIND/NAME [--depth N] [--direction up\|down\|both]` | 리소스 하나의 주변 그래프 |
| `impact KIND/NAME [--action delete\|change\|unavailable] [--depth N]` | 영향 분석 |
| `check [-o text\|json]` | 깨진 참조. 문제가 있으면 exit 1 |
| `version` | 버전 출력 |

| 옵션 | 설명 |
|---|---|
| `-n`, `--namespace` / `-A` | 대상 네임스페이스 (기본: kubeconfig의 네임스페이스) |
| `--kubeconfig`, `--context` | kubectl과 같은 클러스터 선택 |
| `-f PATH` | 클러스터 대신 매니페스트 파일·디렉터리 읽기 (반복 가능) |
| `--secrets none\|metadata` | 메타데이터만으로 Secret 참조 확인 (`list secrets` 필요) |
| `--lang en\|ko` | 출력 언어 (또는 `KUBECTL_TOPO_LANG`) |
| `-o`, `--output FILE` | 출력 형식, 출력 파일 |

종료 코드: `0` 정상 · `1` `check`에서 문제 발견 · `2` 사용법·연결 오류.
전체 설명은 [docs/cli.md](docs/cli.md)에 있습니다.

## 권한 설정

topo-impact는 읽기만 하며(`list`, `serve`의 실시간 갱신에는 `watch`도 사용), 권한이 일부만 있어도 동작합니다. 조회할 수 없는 리소스는 건너뛰고
*권한 없음*으로 표시합니다.

전용 읽기 전용 계정으로 실행하는 방법:

```sh
kubectl create namespace kube-topology-viewer
kubectl create serviceaccount kube-topology-viewer -n kube-topology-viewer
kubectl apply -f deploy/rbac/clusterrole-readonly.yaml      # ClusterRole + 바인딩, Secret 권한 없음

# 해당 ServiceAccount용 단기 kubeconfig 사용자
TOKEN=$(kubectl create token kube-topology-viewer -n kube-topology-viewer --duration=8h)
kubectl config set-credentials topo-readonly --token="$TOKEN"
kubectl config set-context topo-readonly --cluster="$(kubectl config view --minify -o jsonpath='{.clusters[0].name}')" --user=topo-readonly
kubectl topo-impact check -A --context topo-readonly
```

선택 사항인 [`clusterrole-secrets-metadata.yaml`](deploy/rbac/clusterrole-secrets-metadata.yaml)을
추가하면 `--secrets=metadata`를 쓸 수 있습니다. 프로세스는 메타데이터만 받지만 RBAC로는 이를 강제할 수
없으므로 먼저 [docs/security.md](docs/security.md)를 읽어 주세요.

## 동작 방식

```mermaid
flowchart LR
    K[Kubernetes API<br/>또는 매니페스트] -->|1회 조회| C[수집]
    C --> R[리졸버<br/>근거 · 신뢰도 · 상태]
    R --> G[(그래프)]
    G --> I[영향 분석]
    G --> X[검사]
    G --> E[JSON · DOT · Mermaid · HTML]
    I & X & G --> W[웹 대시보드<br/>127.0.0.1]
    I & X & E --> T[CLI / CI]
```

모든 엣지는 **상태**를 가집니다. `resolved`(확인됨), `dangling`(대상 없음), `not-permitted`
(ReferenceGrant 없음), `forbidden`(권한 없음), `unknown`(미수집). 앞의 두 개만 문제로 보고하므로 권한이
일부만 있어도 `check` 결과가 정확합니다. 자세한 내용은 [docs/architecture.md](docs/architecture.md)를
보세요.

## 비교

|  | topo-impact | Headlamp | KubeView | kubectl tree |
|---|:-:|:-:|:-:|:-:|
| 관계 그래프 | ✅ | ✅ | ✅ | 소유 관계만 |
| 엣지별 필드 근거 | ✅ | – | – | – |
| 영향 분석 | ✅ | – | – | – |
| 깨진 참조 검사 + 종료 코드 | ✅ | – | – | – |
| 매니페스트 검사 (클러스터 불필요) | ✅ | – | – | – |
| Secret 권한 없이 동작 | ✅ | 역할에 따라 | Secret 필요 | ✅ |
| 리소스 편집 | – | ✅ | – | – |

topo-impact는 범용 대시보드가 아닙니다. 기존 대시보드와 함께 쓰는 도구입니다.

## 한계

- **선언된 구성**으로 만듭니다. DNS 이름으로 하는 서비스 간 호출이나 API로 ConfigMap을 직접 읽는
  애플리케이션은 보이지 않으며, 모든 영향 분석 결과에 이 한계가 표시됩니다.
- 참조는 Pod 템플릿에서 읽습니다. rollout 중인 이전 ReplicaSet의 Pod나 webhook이 주입한 볼륨은 보지 못합니다.
- 실시간 갱신은 변경이 몰릴 때마다 화면 전체를 다시 스캔합니다(변경분만 반영하지 않음). 변경이 아주 잦은
  클러스터에서는 몇 초마다 새로 고쳐집니다.

## 로드맵

- [x] 코어·네트워크·Gateway API·스토리지 리소스의 근거 기반 그래프
- [x] 영향 분석(삭제/변경/중단)과 `check`
- [x] 웹 대시보드(우주 → 네임스페이스 은하 → 앱 태양계), 오프라인 HTML, 영어/한국어
- [x] 실시간 갱신 (메타데이터 watch + SSE)
- [ ] NetworkPolicy, RBAC 관계
- [ ] Helm, Argo CD, Flux 그룹화
- [x] 컨테이너 이미지와 Helm 차트 (port-forward 접근)
- [x] krew 배포 (커스텀 인덱스)
- [ ] 인증이 포함된 클러스터 내 접근 (OIDC 프록시)
- [ ] 실제 트래픽을 위한 서비스 메시 / CNI 어댑터

## 문서

상세 문서는 영어로 작성되어 있습니다.

| | |
|---|---|
| [아키텍처](docs/architecture.md) | 컴포넌트, 데이터 흐름, 그래프 모델, 설계 결정, 성능 |
| [관계](docs/relations.md) | 전체 관계, 근거 필드, 신뢰도, 엣지 상태 |
| [영향 분석](docs/impact-analysis.md) | 액션, 심각도, 규칙, 알고리즘, 한계 |
| [CLI](docs/cli.md) | 명령, 옵션, 출력 형식, JSON 구조, 종료 코드 |
| [웹 UI](docs/web-ui.md) | 대시보드 기능, 단축키, HTTP API |
| [보안](docs/security.md) | RBAC, Secret, 네트워크 노출, 내보낸 데이터 |
| [개발](docs/development.md) | 빌드, 테스트, 관계·번역 추가 |

## FAQ

<details>
<summary><b>클러스터를 변경하나요?</b></summary>

아니요. list 요청만 보내며 User-Agent `kube-topology-viewer/<버전>`으로 식별됩니다. 권장 역할에는
쓰기 권한이 없습니다.
</details>

<details>
<summary><b>Secret 참조가 왜 "미검증"인가요?</b></summary>

기본 설정에서는 Secret을 전혀 읽지 않습니다. 선택 역할과 함께 `--secrets=metadata`를 쓰면 존재 여부를
확인합니다. Secret 데이터는 절대 요청하지 않습니다.
</details>

<details>
<summary><b>그래프가 너무 커요. 어떻게 찾나요?</b></summary>

`/`를 누르고 이름을 입력하거나, 리소스를 더블클릭해 주변만 보세요. Pod는 소유자별로 묶이고,
EndpointSlice와 비활성 ReplicaSet은 기본으로 숨겨집니다.
</details>

<details>
<summary><b>팀에 대시보드를 공유할 수 있나요?</b></summary>

Helm 차트로 설치하면 그 네임스페이스에서 `port-forward` 권한이 있는 사람은 누구나 차트의 읽기 전용 권한으로
볼 수 있습니다. 그보다 넓게 노출하려면 인증 프록시가 필요합니다(로드맵). 클러스터 권한이 없는 사람에게는 `-o html`
오프라인 스냅샷을 공유하세요.
</details>

## 기여

```sh
make test      # go vet + 단위 테스트
make lint      # gofmt 검사
make vuln      # govulncheck: 소스와 빌드된 바이너리에 알려진 취약점이 없어야 함
```

관계나 번역 추가 방법은 [docs/development.md](docs/development.md)에 있습니다. 동작을 바꾸는 PR에는
테스트와 문서를 함께 넣어 주세요.

## 보안

취약점은 공개 이슈 대신 [SECURITY.md](SECURITY.md)에 안내된 비공개 경로로 알려 주세요. 위협 모델은 [docs/security.md](docs/security.md)에 있습니다.

## 라이선스

[Apache License 2.0](LICENSE).
