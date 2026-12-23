import './stars';
import { Assembly, reduced, wirePauseButtons, type Step } from './assembly';

const figure = (id: string) => new Assembly(document.querySelector<HTMLElement>(`[data-assembly="${id}"]`)!);
const root = document.documentElement;

/* Hero */
const hero = figure('hero');
if (!reduced.matches && scrollY < 200) {
  hero.ready().then(() => {
    hero.build();
    root.classList.remove('intro');
  });
} else root.classList.remove('intro');
const replay = document.querySelector<HTMLButtonElement>('[data-replay]')!;
replay.hidden = reduced.matches;
replay.addEventListener('click', () => hero.build());
reduced.addEventListener('change', () => (replay.hidden = reduced.matches));

/* The five steps: scrolling on wide screens, a stepper on narrow ones */
const build = figure('steps');
const steps = [...document.querySelectorAll<HTMLElement>('[data-step-text]')];
const status = document.querySelector<HTMLElement>('[data-step-status]')!;
const pegs = document.querySelectorAll<HTMLElement>('.pegs i');
const prev = document.querySelector<HTMLButtonElement>('[data-step-prev]')!;
const next = document.querySelector<HTMLButtonElement>('[data-step-next]')!;
const narrow = matchMedia('(max-width: 899px)');
let current: Step = 1;

function show(step: Step, animate = true) {
  current = step;
  build.step(step, animate);
  steps.forEach((s, i) => {
    s.classList.toggle('is-current', i + 1 === step);
    s.classList.toggle('is-done', i + 1 < step);
    pegs[i].classList.toggle('is-done', i < step);
  });
  status.textContent = `Step ${step} of ${steps.length}: ${steps[step - 1].querySelector('h3')!.textContent}`;
  // aria-disabled keeps keyboard focus on the button at either end
  prev.setAttribute('aria-disabled', String(step === 1));
  next.setAttribute('aria-disabled', String(step === steps.length));
}
show(1, false);

let target: Step | null = null;
const onLine = new IntersectionObserver(
  (entries) => {
    if (narrow.matches) return;
    for (const e of entries) {
      if (!e.isIntersecting) continue;
      const step = (steps.indexOf(e.target as HTMLElement) + 1) as Step;
      if (target && step !== target) continue;
      target = null;
      if (step !== current) show(step);
    }
  },
  { rootMargin: '-48% 0px -48% 0px' },
);
steps.forEach((s) => onLine.observe(s));
for (const type of ['wheel', 'touchmove'] as const) addEventListener(type, () => (target = null), { passive: true });

function go(delta: number) {
  const step = current + delta;
  if (step < 1 || step > steps.length) return;
  show(step as Step);
  if (narrow.matches) return;
  target = step as Step;
  steps[step - 1].scrollIntoView({ block: 'center', behavior: reduced.matches ? 'auto' : 'smooth' });
}
prev.addEventListener('click', () => go(-1));
next.addEventListener('click', () => go(1));

/* Swap a part: backend and protocol */
const PROTO = {
  nvme: { name: 'NVMe-oF/TCP', from: 'nvmet', to: 'to nvme_tcp', port: 'port 4420' },
  iscsi: { name: 'iSCSI', from: 'LIO', to: 'to iscsi_tcp', port: 'port 3260' },
  nfs: { name: 'NFSv4.2', from: 'nfsd', to: 'to nfsv4', port: 'port 2049' },
};
const STORE = {
  zvol: { pool: 'zfs', volume: 'zvol', name: 'a ZFS zvol' },
  dataset: { pool: 'zfs', volume: 'dataset', name: 'a ZFS dataset' },
  lv: { pool: 'lvm', volume: 'LV', name: 'an LVM logical volume' },
};
type Proto = keyof typeof PROTO;
type Store = keyof typeof STORE;

const mix = figure('mix');
const form = document.querySelector<HTMLFormElement>('[data-mix]')!;
const verdict = form.querySelector<HTMLElement>('[data-verdict]')!;
const fix = form.querySelector<HTMLButtonElement>('[data-fix]')!;
const yaml = document.querySelector<HTMLElement>('[data-yaml]')!;
const pick = (name: string) => (form.elements.namedItem(name) as RadioNodeList).value;
const choose = (name: string, value: string) => ((form.elements.namedItem(name) as RadioNodeList).value = value);

const off = (el: SVGGElement) => el.dataset.in!.split(',').map(Number) as [number, number];
let shownPool = 'zfs'; // the pool on the plate; differs from the choice while a swap is under way
let timer = 0;

const fits = (store: Store, proto: Proto) => (store === 'dataset') === (proto === 'nfs');

function describe(store: Store, proto: Proto) {
  if (fits(store, proto))
    return proto === 'nfs'
      ? 'Fits. The dataset is already a filesystem, so nothing gets formatted.'
      : `Fits. The worker gets a block device, formatted ext4 by default or xfs if you ask.`;
  return proto === 'nfs'
    ? `Does not fit. NFS shares a filesystem and ${STORE[store].name} is a block device. A webhook rejects this pair.`
    : `Does not fit. ${PROTO[proto].name} exports block devices and a dataset is a filesystem. A webhook rejects this pair.`;
}

function swap() {
  const store = pick('store') as Store;
  const proto = pick('proto') as Proto;
  const ok = fits(store, proto);
  const pool = STORE[store].pool;
  const poolChanged = pool !== shownPool;

  verdict.textContent = describe(store, proto);
  form.dataset.fits = String(ok);
  fix.hidden = ok;
  if (!ok) fix.textContent = proto === 'nfs' ? 'Use a ZFS dataset' : 'Use NFSv4.2';
  for (const block of yaml.querySelectorAll<HTMLElement>('[data-for]')) {
    const on = block.dataset.for === store || block.dataset.for === proto;
    if (on && block.hidden) block.classList.add('is-new');
    else block.classList.remove('is-new');
    block.hidden = !on;
  }

  // Take the old parts out first, then seat the new ones.
  clearTimeout(timer);
  mix.move('volume', (el) => ({ to: off(el), show: false, ms: 460 }));
  mix.move('pod', (el) => ({ to: off(el), show: false, ms: 460 }));
  mix.move('channel', (el) => ({ to: off(el), show: false, ms: 500, delay: 70 }));
  if (poolChanged) mix.move(`pool-${shownPool}`, (el) => ({ to: off(el), show: false, ms: 500, delay: 140 }));
  timer = window.setTimeout(
    () => {
      const p = PROTO[proto];
      mix.root.dataset.proto = proto;
      mix.root.dataset.fits = String(ok);
      mix.label('proto', p.name);
      mix.label('from', p.from);
      mix.label('to', p.to);
      mix.label('port', p.port);
      mix.label('volume', STORE[store].volume);
      for (const k of ['zfs', 'lvm']) {
        if (k === pool) mix.move(`pool-${k}`, (el) => ({ to: [0, 0], from: poolChanged ? off(el) : undefined, ms: 900 }));
        else mix.move(`pool-${k}`, (el) => ({ to: off(el), show: false, ms: 0 }));
      }
      shownPool = pool;
      const d = poolChanged ? 260 : 0;
      // A pair that does not fit comes down to its slot, is refused, and backs off again.
      mix.move('channel', (el) => {
        const [x, y] = off(el);
        if (ok) return { to: [0, 0], from: [x, y], ms: 1000, delay: d };
        return { to: [x * 0.5, y * 0.5], from: [x, y], via: [[x * 0.1, y * 0.1]], ms: 1500, delay: d };
      });
      if (!ok) return;
      mix.move('volume', (el) => ({ to: [0, 0], from: off(el), ms: 850, delay: d + 560 }));
      mix.move('pod', (el) => ({ to: [0, 0], from: off(el), ms: 1000, delay: d + 780 }));
    },
    reduced.matches ? 0 : 520,
  );
}
mix.move('pool-lvm', (el) => ({ to: off(el), show: false, ms: 0 }));
form.addEventListener('change', swap);
fix.addEventListener('click', () => {
  pick('proto') === 'nfs' ? choose('store', 'dataset') : choose('proto', 'nfs');
  swap();
  form.querySelector<HTMLInputElement>('input[name="store"]:checked')!.focus();
});
// The markup ships disabled, because without this script a choice changes nothing.
for (const set of form.querySelectorAll('fieldset')) set.disabled = false;
// Browsers restore radio choices on reload; match the figure to them.
if (pick('store') !== 'zvol' || pick('proto') !== 'nvme') swap();

wirePauseButtons();
