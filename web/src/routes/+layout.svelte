<script lang="ts">
	import '../app.css';
	import Toasts from '#lib/components/Toasts.svelte';
	import { closeOnOutsideClick } from '#lib/outside.ts';
	import { onMount } from 'svelte';

	let { children } = $props();

	onMount(() => closeOnOutsideClick());
</script>

<!-- The faint gradient a folder icon may be drawn with (K606): defined once, used by every one. -->
<svg width="0" height="0" class="absolute" aria-hidden="true" focusable="false">
	<defs>
		<!-- Two tones of the folder's own colour, lighter above: a little depth, no edge (K719). -->
		<linearGradient id="kb-folder-fade" x1="0" y1="0" x2="0" y2="1">
			<stop offset="0" style="stop-color: color-mix(in srgb, var(--kc-type-folder) 55%, white)" />
			<stop offset="1" style="stop-color: var(--kc-type-folder)" />
		</linearGradient>
		<!-- The quieter one: a little lighter above, not near white (K809). -->
		<linearGradient id="kb-folder-shade" x1="0" y1="0" x2="0" y2="1">
			<stop offset="0" style="stop-color: color-mix(in srgb, var(--kc-type-folder) 80%, white)" />
			<stop offset="1" style="stop-color: var(--kc-type-folder)" />
		</linearGradient>
	</defs>
</svg>
{@render children()}
<Toasts />
