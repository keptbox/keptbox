<script lang="ts">
	import type { Component } from 'svelte';

	let { icon: Icon, title, body }: { icon: Component; title: string; body: string } = $props();
</script>

<div class="flex flex-1 flex-col items-center justify-center px-6 py-24 text-center">
	<div class="mb-5 grid size-14 place-items-center rounded-xl border border-line bg-subtle text-faint">
		<Icon size={26} strokeWidth={1.6} />
	</div>
	<h2 class="text-base font-semibold">{title}</h2>
	<p class="mt-1.5 max-w-sm leading-relaxed text-muted">{body}</p>
</div>
