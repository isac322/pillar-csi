import { watchScroll } from './scroll-cue';

const root = document.documentElement;

/* Theme */
const systemDark = matchMedia('(prefers-color-scheme: dark)');
const themeBtn = document.querySelector<HTMLButtonElement>('[data-theme-toggle]');
const syncThemeLabel = () =>
	themeBtn?.setAttribute('aria-label', root.dataset.theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme');
syncThemeLabel();
// Head.astro has already applied the theme when these run.
systemDark.addEventListener('change', syncThemeLabel);
addEventListener('pageshow', syncThemeLabel);
themeBtn?.addEventListener('click', () => {
	const next = root.dataset.theme === 'dark' ? 'light' : 'dark';
	root.dataset.theme = next;
	// Choosing what the system already shows means following the system again.
	try {
		if ((next === 'dark') === systemDark.matches) localStorage.removeItem('pcsi-theme');
		else localStorage.setItem('pcsi-theme', next);
	} catch {} // storage is blocked: the choice lasts for this page
	syncThemeLabel();
});

/* Navigation drawer (narrow screens) */
const menuBtn = document.querySelector<HTMLButtonElement>('[data-menu]');
const scrim = document.querySelector<HTMLElement>('[data-scrim]');
const nav = document.querySelector<HTMLElement>('.d-nav');
const behindDrawer = ['.d-main', '.d-foot', '.d-brand', '.d-home', '.search-btn', '.d-tools'];
function setMenu(open: boolean) {
	document.body.classList.toggle('nav-open', open);
	menuBtn?.setAttribute('aria-expanded', String(open));
	menuBtn?.setAttribute('aria-label', open ? 'Close navigation' : 'Open navigation');
	if (scrim) scrim.hidden = !open;
	for (const sel of behindDrawer) document.querySelector<HTMLElement>(sel)?.toggleAttribute('inert', open);
	if (open) nav?.querySelector<HTMLElement>('[aria-current]')?.focus();
	else if (nav?.contains(document.activeElement)) menuBtn?.focus();
}
menuBtn?.addEventListener('click', () => setMenu(!document.body.classList.contains('nav-open')));
scrim?.addEventListener('click', () => setMenu(false));

/* Menu groups the reader opened stay open for the visit; the current page's group is always open. */
const OPEN_KEY = 'pcsi-nav-open';
const navGroups = [...document.querySelectorAll<HTMLDetailsElement>('[data-nav-group]')];
const openGroups: string[] = JSON.parse(sessionStorage.getItem(OPEN_KEY) ?? '[]');
for (const g of navGroups) {
	if (openGroups.includes(g.dataset.navGroup!)) g.open = true;
	g.querySelector('summary')?.addEventListener('click', () => {
		// The click fires before the group toggles.
		const rest = openGroups.filter((l) => l !== g.dataset.navGroup);
		openGroups.splice(0, openGroups.length, ...rest, ...(g.open ? [] : [g.dataset.navGroup!]));
		sessionStorage.setItem(OPEN_KEY, JSON.stringify(openGroups));
	});
}

/* Scroll only the box (never the window) to bring an item into view. */
function revealIn(box: HTMLElement | null | undefined, item: HTMLElement | null | undefined, at = 0.5) {
	if (!box || !item) return;
	const top = item.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop;
	box.scrollTop = Math.max(0, top - box.clientHeight * at + item.offsetHeight / 2);
}
revealIn(nav, nav?.querySelector<HTMLElement>('[aria-current]'));

/* Wide tables: fade the hidden edge and show a "scroll sideways" cue while a table overflows */
for (const wrap of document.querySelectorAll<HTMLElement>('.table-wrap')) {
	const cue = document.createElement('p');
	cue.className = 'scroll-cue';
	cue.hidden = true;
	cue.innerHTML = 'Scroll sideways for more columns <span aria-hidden="true">→</span>';
	wrap.before(cue);
	const head = wrap.closest('.prose') ? findHeading(wrap) : null;
	if (head) wrap.setAttribute('aria-label', `Table: ${head}`);
	watchScroll(wrap, cue);
}
function findHeading(el: Element): string | null {
	for (let n = el.previousElementSibling; n; n = n.previousElementSibling) if (/^H[2-4]$/.test(n.tagName)) return n.textContent?.trim() || null;
	return null;
}

/* Tabs, synced by syncKey across the page and visits */
const TAB_KEY = 'pcsi-tabs';
const tabStore: Record<string, string> = JSON.parse(localStorage.getItem(TAB_KEY) ?? '{}');
const tabGroups = [...document.querySelectorAll<HTMLElement>('[data-tabs]')];

/** Slide the brass marker under the selected tab. */
function seatMarker(list: HTMLElement) {
	const tab = list.querySelector<HTMLElement>(':scope > [aria-selected="true"]');
	if (!tab) return;
	const box = { x: tab.offsetLeft, y: tab.offsetTop, w: tab.offsetWidth, h: tab.offsetHeight };
	for (const [k, v] of Object.entries(box)) list.style.setProperty(`--${k}`, `${v}px`);
}

function selectTab(group: HTMLElement, label: string, focus = false) {
	const tabs = [...group.querySelectorAll<HTMLButtonElement>(':scope > .tab-list > [role="tab"]')];
	const panels = [...group.querySelectorAll<HTMLElement>(':scope > .tab-panels > .tab-panel')];
	const idx = tabs.findIndex((t) => t.dataset.label === label);
	if (idx < 0) return;
	tabs.forEach((t, i) => {
		t.setAttribute('aria-selected', String(i === idx));
		t.tabIndex = i === idx ? 0 : -1;
	});
	panels.forEach((p, i) => (p.hidden = i !== idx));
	seatMarker(tabs[idx].parentElement!);
	if (focus) tabs[idx].focus();
}

for (const group of tabGroups) {
	const tabs = [...group.querySelectorAll<HTMLButtonElement>(':scope > .tab-list > [role="tab"]')];
	const panels = [...group.querySelectorAll<HTMLElement>(':scope > .tab-panels > .tab-panel')];
	panels.forEach((p, i) => {
		const tab = tabs[i];
		if (!tab) return;
		p.id = tab.getAttribute('aria-controls') ?? '';
		p.setAttribute('aria-labelledby', tab.id);
		p.tabIndex = 0;
	});
	group.classList.add('is-ready');
	const list = group.querySelector<HTMLElement>(':scope > .tab-list');
	if (list) new ResizeObserver(() => seatMarker(list)).observe(list);
	const key = group.dataset.syncKey;
	selectTab(group, (key && tabStore[key]) || tabs[0]?.dataset.label || '');

	group.querySelector('.tab-list')?.addEventListener('click', (e) => {
		const tab = (e.target as HTMLElement).closest<HTMLButtonElement>('[role="tab"]');
		if (!tab?.dataset.label) return;
		const label = tab.dataset.label;
		if (!key) return selectTab(group, label);
		// Keep the clicked group fixed on screen while synced groups above it change height.
		const before = group.getBoundingClientRect().top;
		tabStore[key] = label;
		localStorage.setItem(TAB_KEY, JSON.stringify(tabStore));
		for (const g of tabGroups) if (g.dataset.syncKey === key) selectTab(g, label);
		window.scrollBy(0, group.getBoundingClientRect().top - before);
	});
	group.querySelector('.tab-list')?.addEventListener('keydown', (e) => {
		const ev = e as KeyboardEvent;
		const cur = tabs.findIndex((t) => t.getAttribute('aria-selected') === 'true');
		const step = ev.key === 'ArrowRight' ? 1 : ev.key === 'ArrowLeft' ? -1 : 0;
		if (!step) return;
		ev.preventDefault();
		const nextTab = tabs[(cur + step + tabs.length) % tabs.length];
		nextTab.click();
		nextTab.focus();
	});
}

/* Copy buttons on code blocks */
document.addEventListener('click', async (e) => {
	const btn = (e.target as HTMLElement).closest<HTMLButtonElement>('[data-copy]');
	if (!btn) return;
	const pre = btn.closest('figure')?.querySelector('pre');
	const code = pre?.innerText ?? '';
	try {
		await navigator.clipboard.writeText(code.replace(/\n$/, ''));
		btn.textContent = 'Copied';
	} catch {
		// Clipboard API refused: select the code so the keyboard shortcut copies it.
		if (pre) {
			const range = document.createRange();
			range.selectNodeContents(pre);
			getSelection()?.removeAllRanges();
			getSelection()?.addRange(range);
		}
		btn.textContent = /Mac|iPhone|iPad/.test(navigator.platform) ? 'Press ⌘C' : 'Press Ctrl+C';
	}
	btn.classList.add('is-done');
	setTimeout(() => {
		btn.textContent = 'Copy';
		btn.classList.remove('is-done');
	}, 1600);
});

/* Table of contents: mark the section in view, open its subsections, and keep the entry visible */
const tocLinks = new Map([...document.querySelectorAll<HTMLAnchorElement>('[data-toc-link]')].map((a) => [a.dataset.tocLink!, a]));
if (tocLinks.size) {
	const toc = document.querySelector<HTMLElement>('.d-toc');
	const heads = [...tocLinks.keys()].map((id) => document.getElementById(id)).filter(Boolean) as HTMLElement[];
	const parts = [...document.querySelectorAll<HTMLElement>('[data-toc-section]')];
	toc?.classList.add('is-ready');
	let last: HTMLAnchorElement | undefined;
	const onScroll = () => {
		let current = heads[0];
		for (const h of heads) if (h.getBoundingClientRect().top < 140) current = h;
		const link = tocLinks.get(current?.id ?? '');
		if (link === last) return;
		tocLinks.forEach((a) => a.classList.toggle('is-current', a === link));
		parts.forEach((p) => p.classList.toggle('is-open', p.contains(link ?? null)));
		if (link && toc && toc.scrollHeight > toc.clientHeight) {
			const lt = link.getBoundingClientRect().top - toc.getBoundingClientRect().top;
			if (lt < 0 || lt > toc.clientHeight - link.offsetHeight) revealIn(toc, link, 1 / 3);
		}
		last = link;
	};
	addEventListener('scroll', onScroll, { passive: true });
	onScroll();
}

/* Search (Pagefind) */
type PagefindSub = { title: string; url: string; excerpt: string; locations?: number[] };
type PagefindData = { url: string; excerpt: string; meta: { title?: string }; sub_results?: PagefindSub[] };
type PagefindResult = { data: () => Promise<PagefindData> };
type Pagefind = { search: (q: string) => Promise<{ results: PagefindResult[] }>; init?: () => Promise<void> };

/** The section with the most hits on a page, so a result opens at the heading that matched. */
function bestSection(d: PagefindData): PagefindSub | null {
	let best: PagefindSub | null = null;
	for (const s of d.sub_results ?? []) if (!best || (s.locations?.length ?? 0) > (best.locations?.length ?? 0)) best = s;
	return best;
}

const dialog = document.querySelector<HTMLDialogElement>('[data-search]');
const input = document.querySelector<HTMLInputElement>('[data-search-input]');
const list = document.querySelector<HTMLOListElement>('[data-search-results]');
const status = document.querySelector<HTMLElement>('[data-search-status]');
const start = document.querySelector<HTMLElement>('[data-search-start]');
let pagefind: Pagefind | null = null;
let seq = 0;
let openWhenReady = false; // Enter was pressed before the results arrived

async function getPagefind(): Promise<Pagefind | null> {
	if (pagefind) return pagefind;
	try {
		// The Pagefind bundle is generated into dist after `astro build`, so it cannot be a static import.
		const url = '/pagefind/pagefind.js';
		pagefind = (await import(/* @vite-ignore */ url)) as Pagefind;
		await pagefind.init?.();
	} catch {
		pagefind = null;
	}
	return pagefind;
}

function openSearch() {
	if (!dialog || dialog.open) return;
	dialog.showModal();
	input?.focus();
	input?.select();
	getPagefind();
}

document.querySelector('[data-search-open]')?.addEventListener('click', openSearch);
document.querySelector('[data-search-close]')?.addEventListener('click', () => dialog?.close());
dialog?.addEventListener('close', () => (openWhenReady = false));
dialog?.addEventListener('click', (e) => {
	if (e.target === dialog) dialog.close();
});
addEventListener('keydown', (e) => {
	const t = e.target as HTMLElement;
	const typing = t.closest('input, textarea, [contenteditable="true"]');
	if ((e.key === '/' && !typing) || ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k')) {
		e.preventDefault();
		openSearch();
	}
	if (e.key === 'Escape' && document.body.classList.contains('nav-open')) setMenu(false);
});

/* Arrow keys walk the links; Enter in the box opens the first one, once the results match what was typed. */
dialog?.addEventListener('keydown', (e) => {
	const links = [...dialog.querySelectorAll<HTMLAnchorElement>('li a')].filter((a) => a.offsetParent && !a.closest('[inert]'));
	const cur = links.indexOf(document.activeElement as HTMLAnchorElement);
	if (e.key === 'ArrowDown') links[Math.min(cur + 1, links.length - 1)]?.focus();
	else if (e.key === 'ArrowUp') (cur > 0 ? links[cur - 1] : input)?.focus();
	else if (e.key === 'Enter' && e.target === input && !e.isComposing) {
		if (links[0]) links[0].click();
		else openWhenReady = true;
	} else return;
	e.preventDefault();
});

input?.addEventListener('input', async () => {
	const q = input.value.trim();
	if (start) start.hidden = q !== '';
	const mine = ++seq;
	openWhenReady = false;
	if (!list || !status) return;
	list.inert = q !== ''; // results on screen belong to the previous query until the new ones replace them
	if (!q) {
		list.replaceChildren();
		status.textContent = 'Often needed';
		return;
	}
	const pf = await getPagefind();
	if (!pf) {
		status.textContent = 'Search is unavailable in this build. Run npm run build to create the index.';
		return;
	}
	const { results } = await pf.search(q);
	// A docs set this size returns at most a few dozen pages, so render every match and keep the count honest.
	const data = await Promise.all(results.map((r) => r.data()));
	if (mine !== seq) return;
	status.textContent = data.length ? `${data.length} ${data.length === 1 ? 'page matches' : 'pages match'} "${q}".` : `No pages match "${q}". Try a module name, CRD kind, or Helm value.`;
	list.replaceChildren(
		...data.map((d) => {
			const sec = bestSection(d);
			const pageTitle = d.meta.title ?? d.url;
			const li = document.createElement('li');
			const a = document.createElement('a');
			a.href = sec?.url ?? d.url;
			const title = document.createElement('span');
			title.className = 'sr-title';
			title.textContent = pageTitle;
			if (sec && sec.url.includes('#') && sec.title && sec.title !== pageTitle) {
				const where = document.createElement('span');
				where.className = 'sr-section';
				where.textContent = sec.title;
				title.append(' ', where);
			}
			const ex = document.createElement('span');
			ex.className = 'sr-excerpt';
			ex.innerHTML = sec?.excerpt ?? d.excerpt;
			a.append(title, ex);
			a.addEventListener('click', () => dialog?.close());
			li.append(a);
			return li;
		}),
	);
	list.inert = false;
	if (openWhenReady) list.querySelector('a')?.click();
});
