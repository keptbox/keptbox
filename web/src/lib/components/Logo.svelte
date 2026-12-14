<script lang="ts">
	let { size = 24 }: { size?: number } = $props();
</script>

<!-- A box inside a cloud. web/static/favicon.svg is the same drawing. -->
<svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true">
	<rect width="32" height="32" rx="8" class="fill-accent" />
	<path class="fill-accent-fg" d="M9.525 25a6.2 6.2 0 0 1-1.1-12.3 7.6 7.6 0 0 1 14.6-1 6.7 6.7 0 0 1-.6 13.3z" />
	<path
		class="fill-accent"
		d="M11.5 14.5h9a.8.8 0 0 1 .8.8V17H10.7v-1.7a.8.8 0 0 1 .8-.8zM11.7 18.3h8.6v3.3a1 1 0 0 1-1 1h-6.6a1 1 0 0 1-1-1z"
	/>
</svg>
