<script lang="ts">
	import { clock } from '#lib/clock.ts';
	import { X } from '@lucide/svelte';
	import { api, type FileSource, type Node, type PhotoDetails } from '#lib/api.ts';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import CopyButton from './CopyButton.svelte';
	import { dates, formatSize } from './FileList.svelte';

	let { node, source, onclose, onmap }: {
		node: Node; source: FileSource; onclose: () => void; onmap: () => void;
	} = $props();

	let details = $state<PhotoDetails>({});
	let folder = $state<string>();
	let loading = $state(false);
	let failed = $state(false);

	$effect(() => {
		const n = node;
		const controller = new AbortController();
		const { signal } = controller;
		details = {};
		folder = undefined;
		failed = false;
		loading = !!source.photoDetails;
		source.photoDetails?.(n.id, signal).then(
			(data) => { if (!signal.aborted) { details = data; loading = false; } },
			() => { if (!signal.aborted) { failed = true; loading = false; } }
		);
		if (source.photoDetails && n.parent_id) {
			api.node(n.parent_id, signal).then(
				(parent) => { if (!signal.aborted && parent.kind === 'dir') folder = parent.name || t('My files'); },
				() => {}
			);
		}
		return () => controller.abort();
	});

	const taken = $derived(details.taken_at ?? node.taken_at);
	const date = $derived(taken == null ? undefined : dates(locale.current, {
		dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC'
	}).format(taken));
	const number = (n: number, digits = 2) => new Intl.NumberFormat(locale.current, {
		maximumFractionDigits: digits, useGrouping: false
	}).format(n);
	const resolution = $derived(details.width && details.height
		? t('{width} × {height} ({megapixels} MP)', {
			width: details.width, height: details.height, megapixels: number(details.width * details.height / 1_000_000, 2)
		}) : undefined);

	const camera = $derived(details.model && details.make && details.model.toLowerCase().startsWith(details.make.toLowerCase())
		? details.model : [details.make, details.model].filter(Boolean).join(' '));
	const exposure = $derived.by(() => {
		const seconds = details.exposure_time;
		if (!seconds || seconds < 0) return undefined;
		const reciprocal = 1 / seconds;
		const value = reciprocal >= 2 && Math.abs(reciprocal - Math.round(reciprocal)) < 0.05
			? `1/${number(Math.round(reciprocal), 0)}` : number(seconds, 6);
		return t('{value} s', { value });
	});
	const focal = $derived(details.focal_length && t('{value} mm', { value: number(details.focal_length) }));
	const equivalent = $derived(details.focal_length_35mm && t('{value} mm', { value: number(details.focal_length_35mm) }));
	const settings = $derived([
		details.iso && t('ISO {value}', { value: number(details.iso, 0) }),
		details.f_number && t('f/{value}', { value: number(details.f_number) }),
		exposure,
		focal && equivalent ? t('{focal} ({equivalent})', { focal, equivalent }) : focal || equivalent
	].filter(Boolean));
	const place = $derived(details.lat != null && details.lon != null ? { lat: details.lat, lon: details.lon } : undefined);
	const duration = $derived(node.mime?.startsWith('video/') ? details.duration_ms ?? node.duration_ms : undefined);

</script>

<div class="h-full overflow-y-auto overscroll-contain px-5 pb-5">
	<header class="sticky top-0 flex items-center justify-between gap-2 bg-bg py-3">
		<h2 class="text-base font-semibold">{t('Details')}</h2>
		<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-hover" aria-label={t('Close details')} onclick={onclose}>
			<X size={18} />
		</button>
	</header>
	<dl class="space-y-3 text-sm">
		{#if date}<div><dt>{t('Taken')}</dt><dd>{date}</dd></div>{/if}
		<div><dt>{t('Name')}</dt><dd>{node.name}</dd></div>
		{#if node.size >= 0}<div><dt>{t('Size')}</dt><dd>{formatSize(node.size)}</dd></div>{/if}
		{#if resolution}<div><dt>{t('Resolution')}</dt><dd>{resolution}</dd></div>{/if}
		{#if camera}<div><dt>{t('Camera')}</dt><dd>{camera}</dd></div>{/if}
		{#if details.lens}<div><dt>{t('Lens')}</dt><dd>{details.lens}</dd></div>{/if}
		{#if settings.length}
			<div>
				<dt class="sr-only">{t('Camera settings')}</dt>
				<dd class="flex flex-wrap gap-x-3 gap-y-1 rounded-md bg-subtle p-2">
					{#each settings as setting}<span>{setting}</span>{/each}
				</dd>
			</div>
		{/if}
		{#if duration != null}<div><dt>{t('Duration')}</dt><dd>{clock(duration)}</dd></div>{/if}
		{#if place}
			<div>
				<dt>{t('Place')}</dt>
				<dd><a class="text-accent underline underline-offset-2" href={`/map?lat=${place.lat}&lon=${place.lon}`} onclick={onmap}>{number(place.lat, 6)}, {number(place.lon, 6)}</a></dd>
			</div>
		{/if}
		{#if folder}<div><dt>{t('Folder')}</dt><dd>{folder}</dd></div>{/if}
		{#if details.text}
			<div data-photo-text>
				<dt>{t('Text in the photo')}</dt>
				<dd class="mt-1 max-h-72 overflow-y-auto rounded-md bg-subtle p-2 whitespace-pre-line select-text">{details.text}</dd>
				<CopyButton text={details.text} class="mt-2" />
			</div>
		{/if}
	</dl>
	{#if loading}<p role="status" class="mt-4 text-sm text-muted">{t('Loading details…')}</p>{/if}
	{#if failed}<p role="status" class="mt-4 text-sm text-muted">{t('Could not load photo details')}</p>{/if}
</div>

<style>
	dt { color: var(--kc-muted); }
	dd { overflow-wrap: anywhere; }
</style>
