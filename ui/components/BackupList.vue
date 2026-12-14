<template>
	<div class="space-y-2 text-sm">
		<p v-if="!backups.length" class="text-base-content/60">No backups yet</p>
		<div v-for="b in backups" :key="b.id" class="bg-base-300 p-3 rounded space-y-2">
			<div class="flex flex-wrap justify-between gap-2">
				<div class="min-w-0">
					<div class="font-medium">
						<template v-if="showApp">{{ b.app_name }}<span v-if="!b.app_exists" class="text-base-content/60"> (deleted)</span> · </template>{{ formatDate(b.created_at) }}
					</div>
					<div class="text-xs text-base-content/60">
						<template v-if="b.trigger === 'before-restore'">Made before a restore · </template>
						<template v-else-if="b.trigger === 'scheduled'">Scheduled · </template>
						<template v-if="b.size">{{ formatBytes(b.size) }} · </template>{{ places(b) }}
					</div>
				</div>
				<div class="flex items-center gap-1 flex-shrink-0">
					<template v-if="b.status === 'completed'">
						<button v-if="b.app_exists" @click="restoring = b" :disabled="isBusy(b)" class="btn btn-xs btn-primary">Restore</button>
						<button @click="download(b)" class="btn btn-xs btn-ghost" title="Download"><Icon name="mdi:download" size="16" /></button>
					</template>
					<button @click="deleting = b" :disabled="isBusy(b)" class="btn btn-xs btn-ghost text-error" title="Delete">
						<Icon name="mdi:delete" size="16" />
					</button>
				</div>
			</div>

			<div v-if="isBusy(b)" class="flex items-center gap-2 text-xs text-info">
				<Icon name="mdi:loading" size="14" class="animate-spin" />
				{{ b.progress || (b.status === 'deleting' ? 'Deleting' : 'Waiting for another backup') }}
			</div>
			<p v-if="b.error" class="text-xs text-error whitespace-pre-wrap break-words">
				{{ b.status === 'failed' ? 'Backup failed: ' : '' }}{{ b.error }}
			</p>
			<p v-if="b.restore_status === 'failed'" class="text-xs text-error whitespace-pre-wrap break-words">Restore failed: {{ b.restore_error }}</p>
			<p v-else-if="b.restore_status === 'completed'" class="text-xs text-success">Restored on {{ formatDate(b.restored_at) }}</p>
			<div v-if="b.remote_status === 'failed'" class="text-xs text-warning flex flex-wrap items-center gap-2">
				<span class="break-words min-w-0">Copy to S3 failed: {{ b.remote_error }}</span>
				<button @click="upload(b)" class="btn btn-xs">Try again</button>
			</div>
			<ul v-if="b.warnings.length" class="text-xs text-warning list-disc pl-4">
				<li v-for="warning in b.warnings" :key="warning" class="break-words">{{ warning }}</li>
			</ul>
			<details v-if="b.contents.length" class="text-xs text-base-content/60">
				<summary class="cursor-pointer">Contents</summary>
				<ul class="list-disc pl-4 pt-1"><li v-for="item in b.contents" :key="item">{{ item }}</li></ul>
			</details>
		</div>
	</div>

	<NativeDialog :model-value="!!restoring" @update:model-value="restoring = null">
		<div v-if="restoring" class="space-y-4 max-w-lg">
			<h2 class="text-base-content font-semibold text-lg">Restore {{ restoring.app_name }}</h2>
			<p class="text-base-content/70 text-sm">
				The app goes back to how it was on {{ formatDate(restoring.created_at) }}. Everything that changed since then,
				in its files and databases, is replaced. The app is not available during the restore.
			</p>
			<label class="flex items-start gap-2 text-sm">
				<input type="checkbox" v-model="safetyBackup" class="checkbox checkbox-sm">
				<span>Back up the current state first<span class="block text-xs text-base-content/60">Turn this off only if the app is too broken to be backed up</span></span>
			</label>
			<div class="flex justify-end gap-2">
				<button @click="restoring = null" class="btn btn-ghost">Cancel</button>
				<button @click="restore()" class="btn btn-warning">Restore</button>
			</div>
		</div>
	</NativeDialog>

	<NativeDialog :model-value="!!deleting" @update:model-value="deleting = null">
		<div v-if="deleting" class="space-y-4 max-w-lg">
			<h2 class="text-base-content font-semibold text-lg">Delete backup</h2>
			<p class="text-base-content/70 text-sm">
				Delete the backup of {{ deleting.app_name }} from {{ formatDate(deleting.created_at) }}{{ deleting.remote ? ', also on S3' : '' }}?
				This cannot be undone.
			</p>
			<div class="flex justify-end gap-2">
				<button @click="deleting = null" class="btn btn-ghost">Cancel</button>
				<button @click="remove()" class="btn btn-error">Delete</button>
			</div>
		</div>
	</NativeDialog>
</template>

<script setup>
defineProps({
	backups: { type: Array, required: true },
	showApp: { type: Boolean, default: false },
})

const { $axiosApi, $apiUrl } = useNuxtApp()
const snackbar = useSnackbar()
const restoring = ref(null)
const deleting = ref(null)
const safetyBackup = ref(true)

watch(restoring, () => { safetyBackup.value = true }) // turning it off counts for one restore only

const active = ['queued', 'running', 'deleting']
const isBusy = (b) => [b.status, b.remote_status, b.restore_status].some(status => active.includes(status))

const places = (b) => {
	const names = [b.local && 'on this server', b.remote && 'on S3'].filter(Boolean)
	return names.length ? `Stored ${names.join(' and ')}` : 'Not stored'
}

const formatDate = (date) => new Date(date).toLocaleString()

// The list itself is updated through the live stream
const request = async (call) => {
	try {
		return (await call()).data
	} catch (error) {
		snackbar.add({ type: 'error', text: $axiosApi.getError(error).error })
	}
}

const restore = () => {
	const b = restoring.value
	restoring.value = null
	return request(() => $axiosApi.post(`/backups/${b.id}/restore`, { safety_backup: safetyBackup.value }))
}
const remove = () => {
	const b = deleting.value
	deleting.value = null
	return request(() => $axiosApi.delete(`/backups/${b.id}`))
}
const upload = (b) => request(() => $axiosApi.post(`/backups/${b.id}/upload`))

const download = async (b) => {
	const result = await request(() => $axiosApi.post(`/backups/${b.id}/download`))
	if (result?.url) window.location.href = new URL(result.url, $apiUrl).href
}
</script>
