<script lang="ts">
	import { page } from '$app/state';
	import AuthForm from '#lib/AuthForm.svelte';
</script>

<AuthForm mode="invite" token={page.params.token} />
