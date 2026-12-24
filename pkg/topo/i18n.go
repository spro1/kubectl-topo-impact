package topo

import "fmt"

// Supported languages for human-readable text. Codes (OUTAGE, DANGLING), relation
// names and JSON keys stay English so scripts do not depend on the language.
var Languages = []string{"en", "ko"}

// Tr formats a message in lang. The English format string is the catalog key;
// a missing translation falls back to English (i18n_test catches that).
func Tr(lang, format string, a ...any) string {
	if lang == "ko" {
		if k, ok := ko[format]; ok {
			format = k
		}
	}
	return fmt.Sprintf(format, a...)
}

func (g *Graph) t(format string, a ...any) string { return Tr(g.opts.Lang, format, a...) }

// Msg is a message kept untranslated, so a cached graph can be shown in any language.
type Msg struct {
	Format string
	Args   []any
}

func M(format string, a ...any) Msg { return Msg{format, a} }

func (m Msg) In(lang string) string { return Tr(lang, m.Format, m.Args...) }

var ko = map[string]string{
	// build / resolvers
	"duplicate object %s ignored":                   "중복 객체 %s 무시",
	"%s: cannot read pod spec: %v":                  "%s: Pod 스펙을 읽을 수 없음: %v",
	"%s: bad selector: %v":                          "%s: 잘못된 selector: %v",
	"no ReferenceGrant in %s allows this reference": "%s namespace에 이 참조를 허용하는 ReferenceGrant가 없음",

	// impact
	"Declared configuration only: clients that reach this through cluster DNS or read it through the API are not visible.": "선언된 구성만 분석합니다. 클러스터 DNS로 접근하거나 API로 직접 읽는 클라이언트는 알 수 없습니다.",
	"Plain manifests have no Pods, so the Services and routes in front of this workload are not analyzed.":                 "일반 매니페스트에는 Pod가 없으므로 이 워크로드 앞의 Service와 라우트는 분석하지 않았습니다.",
	"Callers using the Service DNS name directly are unknown.":                                                             "Service DNS 이름으로 직접 호출하는 클라이언트는 알 수 없습니다.",
	"%s (%s, %s not modeled)":                                                              "%s (%s, %s 규칙 없음)",
	"deleted by cascade":                                                                   "연쇄 삭제됨",
	"unavailable with its owner":                                                           "소유자와 함께 중단됨",
	"%d/%d Pods lost until the controller replaces them":                                   "컨트롤러가 재생성할 때까지 Pod %d/%d개 손실",
	"no ready endpoints left (0/%d)":                                                       "ready 엔드포인트가 남지 않음 (0/%d)",
	"%d/%d endpoints still ready":                                                          "엔드포인트 %d/%d개 ready 유지",
	"route loses its Gateway; all its paths stop":                                          "라우트가 Gateway를 잃어 모든 경로가 중단됨",
	"requests routed to this backend fail; %d other backend(s) unaffected":                 "이 백엔드로 가는 요청 실패. 다른 백엔드 %d개는 영향 없음",
	"requests routed to this backend fail":                                                 "이 백엔드로 가는 요청 실패",
	"class deleted; its controller may stop serving this":                                  "클래스 삭제됨. 컨트롤러가 이 리소스 처리를 멈출 수 있음",
	"optional reference: Pods start without it":                                            "optional 참조. Pod는 없어도 시작됨",
	"running Pods keep working; new Pods fail to start (%s)":                               "실행 중인 Pod는 유지. 새 Pod는 시작 실패 (%s)",
	"TLS certificate missing; HTTPS for this host fails":                                   "TLS 인증서 없음. 이 호스트의 HTTPS 실패",
	"new certificate is picked up by the controller":                                       "컨트롤러가 새 인증서를 반영함",
	"new Pods are rejected: ServiceAccount missing":                                        "ServiceAccount가 없어 새 Pod 생성이 거부됨",
	"PVC deletion waits until no Pod uses it (pvc-protection)":                             "사용하는 Pod가 없어질 때까지 PVC 삭제가 보류됨 (pvc-protection)",
	"PV deletion waits while the claim is bound (pv-protection)":                           "PVC에 바인딩된 동안 PV 삭제가 보류됨 (pv-protection)",
	"reclaimPolicy Delete: the volume and its data are deleted":                            "reclaimPolicy Delete: 볼륨과 데이터가 삭제됨",
	"reclaimPolicy unknown: with Delete the data is deleted":                               "reclaimPolicy 확인 불가. Delete라면 데이터가 삭제됨",
	"PV becomes Released; data is kept (reclaimPolicy %s)":                                 "PV가 Released 상태가 되고 데이터는 유지됨 (reclaimPolicy %s)",
	"bound volume unaffected; new provisioning with this class fails":                      "바인딩된 볼륨은 영향 없음. 이 클래스로 새 프로비저닝은 실패",
	"autoscaling stops; replicas stay at the current value":                                "오토스케일링 중단. replica는 현재 값에 고정",
	"voluntary disruptions are no longer limited":                                          "자발적 중단(drain 등)이 더 이상 제한되지 않음",
	"%d Pods affected but the PDB allows %d disruptions: drains and evictions are blocked": "Pod %d개가 영향받지만 PDB 허용치는 %d개. drain과 eviction이 막힘",
	"runs on this Node":                                                                    "이 노드에서 실행 중",
	"%s: not applied until the Pods restart (rollout)":                                     "%s: Pod 재시작(rollout) 전까지 반영되지 않음",
	"volume: updated in place by the kubelet (about a minute)":                             "volume: kubelet이 자동 반영 (약 1분)",
	"subPath mount: not updated until the Pods restart":                                    "subPath 마운트: Pod 재시작 전까지 반영되지 않음",
	"imagePullSecret: used on the next image pull":                                         "imagePullSecret: 다음 이미지 pull부터 사용",

	// check
	"owner %s not found (orphaned or awaiting garbage collection)": "소유자 %s 없음 (고아 객체이거나 GC 대기 중)",
	"%s %s is missing":         "%s %s 없음",
	"selector matches no Pods": "selector와 일치하는 Pod가 없음",
	"0/%d endpoints ready":     "ready 엔드포인트 0/%d",

	// lookup
	"expected KIND/NAME, got %q":          "KIND/NAME 형식이어야 합니다: %q",
	"%s not found in the collected scope": "수집 범위에서 %s를 찾을 수 없습니다",
	"%s is ambiguous: %v (use -n)":        "%s가 여러 개입니다: %v (-n으로 지정하세요)",

	// source
	"Secrets not collected; Secret references are unverified (use --secrets=metadata)": "Secret을 수집하지 않아 Secret 참조는 미검증으로 표시됩니다 (--secrets=metadata 사용)",
	"no permission to list %s; its references are marked forbidden":                    "%s 조회 권한이 없어 해당 참조는 forbidden으로 표시됩니다",
	"%s/%s not served by this cluster":                                                 "이 클러스터는 %s/%s를 제공하지 않습니다",

	// cli
	"error: %v":                                              "오류: %v",
	"warning: %s":                                            "경고: %s",
	"unknown command %q (see --help)":                        "알 수 없는 명령 %q (--help 참고)",
	"%s: unexpected arguments %v":                            "%s: 잘못된 인자 %v",
	"--secrets must be none or metadata":                     "--secrets는 none 또는 metadata여야 합니다",
	"--lang must be en or ko":                                "--lang은 en 또는 ko여야 합니다",
	"unknown output %q":                                      "알 수 없는 출력 형식 %q",
	"--action must be delete, change or unavailable":         "--action은 delete, change, unavailable 중 하나여야 합니다",
	"--direction must be up, down or both":                   "--direction은 up, down, both 중 하나여야 합니다",
	"Target  %s %s  (%s)":                                    "대상  %s %s  (%s)",
	"Direct impact":                                          "직접 영향",
	"Indirect impact":                                        "간접 영향",
	"No impact found by the modeled rules.":                  "정의된 규칙으로는 영향이 발견되지 않았습니다.",
	"Not analyzed (dependents with no rule for this action)": "분석하지 않음 (이 액션에 대한 규칙이 없는 의존 리소스)",
	"Serving on %s (Ctrl+C to stop)":                         "%s 에서 실행 중 (Ctrl+C로 종료)",
	"Limits":                                                 "한계",
	"%d problem(s)":                                          "문제 %d건",
	", %d reference(s) not verified (no permission or not collected)": ", 미검증 참조 %d건 (권한 없음 또는 미수집)",
}
