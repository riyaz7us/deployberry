<template>
	<div class="px-4 py-3 sm:px-6 sm:py-4 space-y-6">
		<div>
			<h1 class="text-xl font-semibold text-base-content">Backups</h1>
			<p class="text-base-content/60 text-sm">Files, volumes and databases of your container apps. Start or schedule them on the app's page.</p>
		</div>

		<!-- Storage -->
		<form v-if="form" @submit.prevent="save" class="card p-4 bg-base-200 space-y-4 text-sm">
			<h2 class="font-semibold">Storage</h2>
			<label class="flex items-start gap-2">
				<input type="checkbox" v-model="form.local" class="checkbox checkbox-sm">
				<span>This server<span class="block text-xs text-base-content/60">Fast to restore, but lost together with the server</span></span>
			</label>
			<label class="flex items-start gap-2">
				<input type="checkbox" v-model="form.s3.enabled" class="checkbox checkbox-sm">
				<span>S3-compatible storage<span class="block text-xs text-base-content/60">
					{{ form.local ? 'Each backup is copied there after it is stored on this server' : 'Backups are stored only there' }}
				</span></span>
			</label>

			<div v-if="form.s3.enabled" class="grid grid-cols-1 md:grid-cols-2 gap-4">
				<div v-for="field in fields" :key="field.key">
					<label class="label text-xs font-semibold" :for="`s3-${field.key}`">{{ field.label }}</label>
					<input :id="`s3-${field.key}`" v-model="form.s3[field.key]" :type="field.secret ? 'password' : 'text'" autocomplete="off"
						:required="field.required && !(field.secret && hasSecretKey)" class="input input-sm input-bordered w-full font-mono text-xs"
						:placeholder="field.secret && hasSecretKey ? 'Leave empty to keep the saved key' : field.placeholder" />
					<p v-if="field.help" class="text-xs text-base-content/60 mt-1">{{ field.help }}</p>
				</div>
			</div>

			<p v-if="error" class="text-error text-xs whitespace-pre-wrap break-words">{{ error }}</p>
			<button type="submit" :disabled="saving" class="btn btn-sm btn-primary">
				<span v-if="saving" class="loading loading-spinner loading-xs"></span>
				{{ saving ? 'Testing the storage…' : 'Save' }}
			</button>
		</form>

		<!-- Recovery key -->
		<div class="card p-4 bg-base-200 space-y-2 text-sm">
			<h2 class="font-semibold">Recovery key</h2>
			<p class="text-base-content/70">
				All backups are encrypted with this key. Keep a copy outside of this server:
				without it, backups on S3 cannot be opened when the server is lost.
			</p>
			<code v-if="recoveryKey" class="block bg-base-300 p-2 rounded select-all break-all">{{ recoveryKey }}</code>
			<button v-else @click="showKey" class="btn btn-sm">Show the key</button>
		</div>

		<!-- Schedules -->
		<div v-if="schedules.length" class="card p-4 bg-base-200 space-y-2 text-sm">
			<h2 class="font-semibold">Schedules</h2>
			<div v-for="s in schedules" :key="s.application_id" class="flex flex-wrap justify-between gap-x-4 gap-y-1">
				<NuxtLink :to="`/applications/${s.application_id}`" class="link link-hover font-medium">{{ s.app_name }}</NuxtLink>
				<span v-if="s.schedule" class="text-base-content/70">
					{{ describeCron(s.schedule.cron) }} · next {{ new Date(s.schedule.next_run_at).toLocaleString() }}
				</span>
				<span v-else class="text-warning">No scheduled backups</span>
			</div>
		</div>

		<div class="card p-4 bg-base-200 space-y-3">
			<h2 class="font-semibold">All backups</h2>
			<p v-if="!backups" class="text-sm text-base-content/60">Loading…</p>
			<BackupList v-else :backups="backups" show-app />
		</div>
	</div>
</template>

<script setup>
useHead({ title: 'Backups' })
const { $axiosApi } = useNuxtApp()
const snackbar = useSnackbar()

const backups = ref(null)
useLive('backups', (data) => { backups.value = data })

const form = ref(null)
const hasSecretKey = ref(false)
const saving = ref(false)
const error = ref('')
const recoveryKey = ref('')
const schedules = ref([])

const fields = [
	{ key: 'endpoint', label: 'Endpoint', placeholder: 'https://s3.example.com', required: true },
	{ key: 'region', label: 'Region (optional)', placeholder: 'us-east-1' },
	{ key: 'bucket', label: 'Bucket', placeholder: 'my-backups', required: true },
	{ key: 'folder', label: 'Folder', required: true, help: 'Use another one for each server' },
	{ key: 'access_key', label: 'Access key', required: true },
	{ key: 'secret_key', label: 'Secret key', required: true, secret: true },
]

const load = async () => {
	const { data } = await $axiosApi.get('/backups/settings')
	form.value = data.data
	hasSecretKey.value = data.has_secret_key
}

const loadSchedules = async () => {
	schedules.value = (await $axiosApi.get('/backups/schedules')).data.data
}

const save = async () => {
	saving.value = true
	error.value = ''
	try {
		await $axiosApi.put('/backups/settings', form.value)
		snackbar.add({ type: 'success', text: 'Backup settings saved' })
		await load()
	} catch (e) {
		error.value = $axiosApi.getError(e).error
	} finally {
		saving.value = false
	}
}

const showKey = async () => {
	try {
		recoveryKey.value = (await $axiosApi.get('/backups/recovery-key')).data.key
	} catch (e) {
		snackbar.add({ type: 'error', text: $axiosApi.getError(e).error })
	}
}

onMounted(() => {
	Promise.all([load(), loadSchedules()]).catch((e) => { snackbar.add({ type: 'error', text: $axiosApi.getError(e).error }) })
})
</script>
