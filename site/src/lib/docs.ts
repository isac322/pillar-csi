import { getCollection, type CollectionEntry } from 'astro:content';

export type DocEntry = CollectionEntry<'docs'>;

export interface NavItem {
	label: string;
	href: string;
}

export interface NavGroup {
	label: string;
	items: NavItem[];
}

/** The menu, grouped by what the reader wants to do. Every page appears once; the build fails otherwise. */
const NAV: [group: string, pages: [slug: string, label: string][]][] = [
	[
		'Get started',
		[
			['', 'Overview'],
			['tutorials/first-pvc', 'Your first volume'],
			['how-to/install-helm', 'Install with Helm'],
			['reference/prerequisites', 'Prerequisites'],
		],
	],
	[
		'Prepare storage',
		[
			['how-to/prepare-zfs-node', 'ZFS storage node'],
			['how-to/prepare-lvm-node', 'LVM storage node'],
		],
	],
	[
		'Protocols',
		[
			['how-to/tune-nvmeof', 'NVMe-oF/TCP'],
			['how-to/configure-iscsi', 'iSCSI'],
			['how-to/configure-nfs', 'NFS'],
		],
	],
	[
		'Work with volumes',
		[
			['how-to/expand-volume', 'Expand a volume'],
			['how-to/volume-overrides', 'Override settings'],
			['how-to/local-attach', 'Attach locally'],
			['how-to/import-zvol', 'Import a zvol'],
			['how-to/import-lv', 'Adopt an LVM volume'],
			['how-to/import-filesystem', 'Adopt files'],
		],
	],
	[
		'Run and repair',
		[
			['how-to/troubleshooting', 'Troubleshooting'],
			['how-to/monitoring', 'Monitor and trace'],
			['how-to/upgrade', 'Upgrade'],
			['how-to/node-maintenance', 'Reboot or drain a node'],
			['how-to/configure-mtls', 'Turn on mTLS'],
			['how-to/recover-export-spec', 'Fix ExportSpecMissing'],
		],
	],
	[
		'Reference',
		[
			['reference/support-matrix', 'Support matrix'],
			['reference/helm-values', 'Helm values'],
			['reference/crd', 'CRD fields'],
			['reference/annotations', 'Annotations and labels'],
		],
	],
	[
		'Background',
		[
			['explanation/architecture', 'Architecture'],
			['explanation/fencing-and-consistency', 'Fencing'],
			['explanation/comparison', 'Compare drivers'],
			['community/faq', 'FAQ'],
			['community/contributing', 'Contributing'],
		],
	],
];

const href = (slug: string) => (slug ? `/docs/${slug}/` : '/docs/');

export const groups: NavGroup[] = NAV.map(([label, pages]) => ({
	label,
	items: pages.map(([slug, label]) => ({ label, href: href(slug) })),
}));

/** `docs/how-to/install-helm` -> `how-to/install-helm`; the docs index -> undefined. */
export function slugOf(entry: DocEntry): string | undefined {
	const rel = (entry.filePath ?? '').replace(/^.*src\/content\/docs\/docs\//, '').replace(/\.(md|mdx)$/, '');
	return rel === 'index' ? undefined : rel;
}

export const hrefOf = (entry: DocEntry) => href(slugOf(entry) ?? '');

export async function loadDocs(): Promise<DocEntry[]> {
	const all = await getCollection('docs');
	const pages = all.map(hrefOf).sort();
	const listed = groups.flatMap((g) => g.items.map((i) => i.href)).sort();
	if (pages.join() !== listed.join()) {
		const missing = pages.filter((p) => !listed.includes(p));
		const extra = listed.filter((p, i) => !pages.includes(p) || listed.indexOf(p) !== i);
		throw new Error(`src/lib/docs.ts NAV is out of step. Not in the menu: [${missing}]. No page, or listed twice: [${extra}].`);
	}
	return all;
}
