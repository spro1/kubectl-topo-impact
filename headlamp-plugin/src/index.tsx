/*
 * topo-impact for Headlamp: "what breaks if this goes away" on every resource page, and a
 * cluster-wide list of broken references. The analysis is pkg/topo from
 * github.com/spro1/kubectl-topo-impact, run in the browser as WebAssembly.
 */
import {
  DetailsViewSectionProps,
  registerDetailsViewSection,
  registerRoute,
  registerSidebarEntry,
  Utils,
} from '@kinvolk/headlamp-plugin/lib';
import { SectionBox, SimpleTable, StatusLabel } from '@kinvolk/headlamp-plugin/lib/CommonComponents';
import { Box, Button, ButtonGroup, CircularProgress, Typography } from '@mui/material';
import { useEffect, useState } from 'react';
import { collect, nodeId } from './collect';
import { call, topo } from './wasm';

interface GNode {
  id: string;
  kind: string;
  namespace?: string;
  name: string;
}
interface Problem {
  code: string;
  node: string;
  message: string;
  fieldPath?: string;
}
interface Analysis {
  ids: Set<string>;
  nodes: Map<string, GNode>;
  problems: Problem[];
  unverified: number;
  at: Date;
  /** Namespace the scan fell back to (namespace-scoped permissions), or null for the cluster. */
  scope: string | null;
}
interface Finding {
  node: string;
  severity: 'outage' | 'degraded' | 'action-required' | 'info';
  reason: string;
  path: string[];
}
interface ImpactResult {
  findings: Finding[];
  unanalyzed?: string[];
  limits: string[];
}

const TEXT = {
  en: {
    section: 'Impact analysis (topo-impact)',
    whatIf: 'What if this is…',
    delete: 'Deleted',
    change: 'Changed',
    unavailable: 'Unavailable',
    analyzing: 'Reading the cluster…',
    noImpact: 'No impact found by the modeled rules.',
    severity: 'Severity',
    resource: 'Resource',
    reason: 'Reason',
    via: 'Via',
    unanalyzed: 'Not analyzed (dependents with no rule for this action)',
    limits: 'Limits',
    problemsHere: 'Broken references of this resource',
    page: 'Broken references',
    sidebar: 'Topo impact',
    code: 'Problem',
    message: 'Message',
    field: 'Field',
    none: 'No broken references.',
    unverified: (n: number) => `${n} reference(s) not verified (no permission or not collected).`,
    scanned: (d: Date) => `Scanned ${d.toLocaleTimeString()}`,
    rescan: 'Rescan',
  },
  ko: {
    section: '영향 분석 (topo-impact)',
    whatIf: '이 리소스가…',
    delete: '삭제되면',
    change: '변경되면',
    unavailable: '중단되면',
    analyzing: '클러스터를 읽는 중…',
    noImpact: '모델링된 규칙으로는 영향이 발견되지 않았습니다.',
    severity: '심각도',
    resource: '리소스',
    reason: '이유',
    via: '경로',
    unanalyzed: '분석하지 않음 (이 액션에 대한 규칙이 없는 의존 리소스)',
    limits: '한계',
    problemsHere: '이 리소스의 깨진 참조',
    page: '깨진 참조',
    sidebar: 'Topo impact',
    code: '문제',
    message: '내용',
    field: '필드',
    none: '깨진 참조가 없습니다.',
    unverified: (n: number) => `참조 ${n}개는 확인하지 못했습니다 (권한 없음 또는 수집 안 됨).`,
    scanned: (d: Date) => `${d.toLocaleTimeString()} 스캔`,
    rescan: '다시 스캔',
  },
};
type Lang = keyof typeof TEXT;

// Headlamp keeps its UI language on <html lang>. The plugin i18n instance from
// useTranslation() is null for plugins without translation files, so it cannot tell.
function useLang(): Lang {
  return document.documentElement.lang?.startsWith('ko') ? 'ko' : 'en';
}

// One scan per cluster and language, reused for a minute across resource pages. A scan
// that fell back to one namespace is reused only for resources in that namespace.
let cache: { key: string; at: number; p: Promise<Analysis> } | null = null;

async function analyze(lang: Lang, force = false, namespace?: string): Promise<Analysis> {
  const key = `${Utils.getCluster()}|${lang}`;
  if (!force && cache && cache.key === key && Date.now() - cache.at < 60_000) {
    const a = await cache.p.catch(() => null);
    if (a && (a.scope === null || a.scope === namespace)) return a;
  }
  const p = (async () => {
    const [t, snap] = await Promise.all([topo(), collect(namespace)]);
    const r = call<{ graph: { nodes: GNode[] }; check: { problems: Problem[]; unverified: number } }>(
      t.load(JSON.stringify(snap.objects), JSON.stringify({ ...snap.options, lang }))
    );
    const nodes = new Map(r.graph.nodes.map(n => [n.id, n]));
    return {
      ids: new Set(nodes.keys()),
      nodes,
      problems: r.check.problems,
      unverified: r.check.unverified,
      at: new Date(),
      scope: snap.scope,
    };
  })();
  cache = { key, at: Date.now(), p };
  p.catch(() => {
    if (cache?.p === p) cache = null;
  });
  return p;
}

function useAnalysis(lang: Lang, namespace?: string) {
  const [a, setA] = useState<Analysis | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [force, setForce] = useState(0);
  useEffect(() => {
    let live = true;
    setErr(null);
    analyze(lang, force > 0, namespace).then(
      r => live && setA(r),
      e => live && setErr(String(e?.message || e))
    );
    return () => {
      live = false;
    };
  }, [lang, force, namespace]);
  return { a, err, rescan: () => setForce(f => f + 1) };
}

const label = (a: Analysis | null, id: string) => {
  const n = a?.nodes.get(id);
  if (!n) return id;
  return `${n.kind} ${n.namespace ? n.namespace + '/' : ''}${n.name}`;
};

const tone = (s: Finding['severity']) =>
  s === 'outage' ? 'error' : s === 'degraded' || s === 'action-required' ? 'warning' : '';

function ImpactSection({ resource }: DetailsViewSectionProps) {
  const lang = useLang();
  const T = TEXT[lang];
  const json = resource?.jsonData;
  const ns: string | undefined = json?.metadata?.namespace;
  const { a, err } = useAnalysis(lang, ns);
  const [action, setAction] = useState<string | null>(null);
  const [res, setRes] = useState<ImpactResult | null>(null);
  const [impactErr, setImpactErr] = useState<string | null>(null);
  const id = json ? nodeId(json.apiVersion || '', json.kind, json.metadata?.namespace, json.metadata?.name) : '';

  useEffect(() => {
    setAction(null);
    setRes(null);
  }, [id]);

  if (!json) return null;
  if (a && !a.ids.has(id)) return null; // a kind topo-impact does not model

  const run = async (act: string) => {
    setAction(act);
    setRes(null);
    setImpactErr(null);
    try {
      await analyze(lang, false, ns); // the Go side analyzes the most recently loaded graph
      const t = await topo();
      setRes(call<ImpactResult>(t.impact(id, act, 4)));
    } catch (e: any) {
      setImpactErr(String(e?.message || e));
    }
  };
  const problems = a?.problems.filter(p => p.node === id) || [];

  return (
    <SectionBox title={T.section}>
      {err && <Typography color="error">{err}</Typography>}
      {!a && !err && (
        <Box display="flex" alignItems="center" gap={1}>
          <CircularProgress size={16} /> {T.analyzing}
        </Box>
      )}
      {a && (
        <>
          {problems.length > 0 && (
            <Box mb={2}>
              <Typography variant="subtitle2">{T.problemsHere}</Typography>
              {problems.map((p, i) => (
                <Typography key={i} variant="body2">
                  <StatusLabel status="error">{p.code}</StatusLabel> {p.message}
                  {p.fieldPath ? ` [${p.fieldPath}]` : ''}
                </Typography>
              ))}
            </Box>
          )}
          <Box display="flex" alignItems="center" gap={2} mb={1}>
            <Typography variant="body2">{T.whatIf}</Typography>
            <ButtonGroup size="small" variant="outlined">
              {(['delete', 'change', 'unavailable'] as const).map(act => (
                <Button key={act} variant={action === act ? 'contained' : 'outlined'} onClick={() => run(act)}>
                  {T[act]}
                </Button>
              ))}
            </ButtonGroup>
          </Box>
          {impactErr && <Typography color="error">{impactErr}</Typography>}
          {res && res.findings.length === 0 && <Typography variant="body2">{T.noImpact}</Typography>}
          {res && res.findings.length > 0 && (
            <SimpleTable
              columns={[
                {
                  label: T.severity,
                  getter: (f: Finding) => <StatusLabel status={tone(f.severity)}>{f.severity}</StatusLabel>,
                },
                { label: T.resource, getter: (f: Finding) => label(a, f.node) },
                { label: T.reason, getter: (f: Finding) => f.reason },
                {
                  label: T.via,
                  getter: (f: Finding) =>
                    f.path
                      .slice(1, -1)
                      .map(p => label(a, p))
                      .join(' → '),
                },
              ]}
              data={res.findings}
            />
          )}
          {res && (res.unanalyzed?.length || 0) > 0 && (
            <Box mt={1}>
              <Typography variant="subtitle2">{T.unanalyzed}</Typography>
              <Typography variant="body2">{res.unanalyzed!.join(', ')}</Typography>
            </Box>
          )}
          {res && (
            <Box mt={1}>
              <Typography variant="subtitle2">{T.limits}</Typography>
              {res.limits.map((l, i) => (
                <Typography key={i} variant="body2" color="text.secondary">
                  {l}
                </Typography>
              ))}
            </Box>
          )}
        </>
      )}
    </SectionBox>
  );
}

function ProblemsPage() {
  const lang = useLang();
  const T = TEXT[lang];
  const { a, err, rescan } = useAnalysis(lang);
  return (
    <SectionBox
      title={T.page}
      headerProps={{
        actions: [
          <Button key="rescan" size="small" onClick={rescan}>
            {T.rescan}
          </Button>,
        ],
      }}
    >
      {err && <Typography color="error">{err}</Typography>}
      {!a && !err && (
        <Box display="flex" alignItems="center" gap={1}>
          <CircularProgress size={16} /> {T.analyzing}
        </Box>
      )}
      {a && (
        <>
          <Typography variant="body2" color="text.secondary" mb={1}>
            {T.scanned(a.at)}
            {a.unverified > 0 ? ` · ${T.unverified(a.unverified)}` : ''}
          </Typography>
          <SimpleTable
            columns={[
              { label: T.code, getter: (p: Problem) => <StatusLabel status="error">{p.code}</StatusLabel> },
              { label: T.resource, getter: (p: Problem) => label(a, p.node) },
              { label: T.message, getter: (p: Problem) => p.message },
              { label: T.field, getter: (p: Problem) => p.fieldPath || '' },
            ]}
            data={a.problems}
            emptyMessage={T.none}
          />
        </>
      )}
    </SectionBox>
  );
}

registerDetailsViewSection(ImpactSection);

registerSidebarEntry({
  parent: null,
  name: 'topo-impact',
  label: 'Topo impact',
  url: '/topo-impact',
  icon: 'mdi:graph-outline',
});

registerRoute({
  path: '/topo-impact',
  sidebar: 'topo-impact',
  name: 'topo-impact',
  exact: true,
  component: () => <ProblemsPage />,
});
