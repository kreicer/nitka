<div class="setup">
	<h1>Nitka</h1>
	<p>The wiki has no admin yet. The server writes a one-time setup link to its log when it starts; open it to create the admin account.</p>
	<p class="muted">With Docker Compose:</p>
	<div class="prose"><pre><code>docker compose logs nitka | grep setup</code></pre></div>
	<p class="muted">The link changes on every start; use the last one.</p>
</div>

<style>
	.setup {
		max-width: 420px;
		margin: 12vh auto 0;
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}

	h1 {
		margin: 0;
		font-size: 1.6rem;
	}

	p,
	pre {
		margin: 0;
	}
</style>
