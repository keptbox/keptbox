<script lang="ts">
	// A person's round picture: their initial on a colour of their own.
	let { name, size = 16 }: { name: string; size?: number } = $props();
	const hue = $derived([...name.toLowerCase()].reduce((a, c) => (a * 31 + c.charCodeAt(0)) % 360, 0));
</script>

<span class="grid shrink-0 place-items-center rounded-full font-semibold text-white" style:width="{size}px" style:height="{size}px" style:font-size="{Math.round(size * 0.42)}px" style:background="hsl({hue} 42% 48%)" aria-hidden="true">{name.slice(0, 1).toUpperCase()}</span>
