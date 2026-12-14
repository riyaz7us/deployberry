<template>
  <div class="min-h-screen bg-base-200">
    <div class="max-w-4xl mx-auto p-4 sm:p-6">
      <!-- Header -->
      <div class="text-center mb-8 border-b border-base-300 pb-6">
        <div class="flex items-center justify-center gap-3 mb-3">
          <Icon :name="slug === 'custom' ? 'mdi:docker' : (requirements.icon || 'mdi:package-variant')" size="48"
            class="text-primary" />
          <h1 class="text-3xl font-bold text-base-content">{{ slug === 'custom' ? 'Deploy Custom Container' :
            (requirements.app || slug) }}</h1>
        </div>
        <p class="text-base-content/60 text-sm">Configure and launch your containerized service using Docker Compose
          orchestration</p>
      </div>

      <!-- Loading State -->
      <div v-if="loading" class="flex flex-col justify-center items-center h-64 gap-3">
        <span class="loading loading-spinner loading-lg text-primary"></span>
        <span class="text-xs text-base-content/50">Fetching requirements and manifest settings...</span>
      </div>

      <!-- Error State -->
      <div v-else-if="error" class="alert alert-error mb-6">
        <Icon name="mdi:alert-circle" class="w-5 h-5 shrink-0" />
        <span>{{ error }}</span>
      </div>

      <template v-else>
        <!-- Dependency Warning -->
        <div v-if="requirements.docker_installed === false" class="alert alert-warning mb-6 flex items-start gap-3">
          <Icon name="mdi:alert" class="w-6 h-6 shrink-0 mt-0.5" />
          <div>
            <h3 class="font-bold text-sm">Docker Engine Not Installed</h3>
            <p class="text-xs mt-0.5">Docker and Docker Compose binaries were not found on the host
              system. The panel will attempt to automatically install them during the application build phase.</p>
          </div>
        </div>

        <!-- Step 1: Configuration Form -->
        <div v-if="step === 1" class="card bg-base-100 shadow-xl border border-base-300 p-6 sm:p-8 space-y-6">
          <div>
            <h2 class="text-xl font-bold text-base-content">Deployment Options</h2>
            <p class="text-xs text-base-content/60 mt-1">Setup the source, routing, database, and custom environment
              parameters.</p>
          </div>

          <form @submit.prevent="goToSummary" class="space-y-6">
            <!-- Custom UI deployment selector (Only for slug == 'custom') -->
            <div v-if="slug === 'custom'" class="space-y-4 bg-base-200 p-4 rounded-xl border border-base-300">
              <div class="flex items-center justify-between">
                <h3 class="text-sm font-semibold text-base-content">Container Source</h3>
                <span class="text-xs text-base-content/50">Choose deployment method</span>
              </div>

              <div class="grid grid-cols-2 gap-3">
                <button type="button" @click="customSource = 'git'"
                  :class="['btn btn-sm sm:btn-md gap-2 justify-start', customSource === 'git' ? 'btn-primary' : 'btn-ghost bg-base-100 border border-base-300']">
                  <Icon name="mdi:git" size="20" />
                  <div class="text-left">
                    <div class="font-bold text-xs sm:text-sm">Git Repository</div>
                    <div class="text-[10px] opacity-70 hidden sm:block">Auto-detects Dockerfile / Compose</div>
                  </div>
                </button>

                <button type="button" @click="customSource = 'direct'"
                  :class="['btn btn-sm sm:btn-md gap-2 justify-start', customSource === 'direct' ? 'btn-primary' : 'btn-ghost bg-base-100 border border-base-300']">
                  <Icon name="mdi:docker" size="20" />
                  <div class="text-left">
                    <div class="font-bold text-xs sm:text-sm">Direct Container</div>
                    <div class="text-[10px] opacity-70 hidden sm:block">Public Image or Compose YAML</div>
                  </div>
                </button>
              </div>

              <!-- Git Source Sub-flow -->
              <div v-if="customSource === 'git'" class="space-y-4 pt-3 border-t border-base-300">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="text-xs text-base-content/60">
                    Supports public HTTPS, tokens, or private SSH repos.
                  </span>
                  <SSHKeyManager />
                </div>

                <div class="grid grid-cols-1 md:grid-cols-12 gap-3 items-end">
                  <div class="md:col-span-7">
                    <label class="label text-xs font-semibold">Git Repository URL</label>
                    <input v-model="installForm.gitRepo" required type="text"
                      class="input input-sm input-bordered w-full font-mono text-xs"
                      placeholder="git@github.com:username/repo.git or https://..." />
                  </div>
                  <div class="md:col-span-3">
                    <label class="label text-xs font-semibold">Branch (Optional)</label>
                    <input v-model="installForm.gitBranch" type="text" class="input input-sm input-bordered w-full font-mono text-xs"
                      placeholder="main" />
                  </div>
                  <div class="md:col-span-2">
                    <button type="button" @click="inspectGitRepo" :disabled="gitInspectLoading || !installForm.gitRepo"
                      class="btn btn-sm btn-outline btn-primary w-full gap-1">
                      <span v-if="gitInspectLoading" class="loading loading-spinner loading-xs"></span>
                      <Icon v-else name="mdi:magnify" size="16" />
                      Inspect
                    </button>
                  </div>
                </div>

                <!-- Git Inspect Error -->
                <div v-if="gitInspectError" class="alert alert-error text-xs p-3">
                  <Icon name="mdi:alert-circle" class="w-4 h-4 shrink-0" />
                  <span>{{ gitInspectError }}</span>
                </div>

                <!-- Git Inspect Result -->
                <div v-if="gitInspectResult" class="bg-base-100 p-4 rounded-lg border border-base-300 space-y-3">
                  <div class="flex flex-wrap items-center justify-between gap-2 border-b border-base-200 pb-2">
                    <div class="flex items-center gap-2">
                      <span class="text-xs font-bold text-base-content">Detected Build Type:</span>
                      <span v-if="gitInspectResult.hasCompose && gitInspectResult.hasDockerfile" class="badge badge-sm badge-success">
                        Compose & Dockerfile Found
                      </span>
                      <span v-else-if="gitInspectResult.hasCompose" class="badge badge-sm badge-success">
                        Docker Compose ({{ gitInspectResult.composePath }})
                      </span>
                      <span v-else-if="gitInspectResult.hasDockerfile" class="badge badge-sm badge-info">
                        Dockerfile Found
                      </span>
                      <span v-else class="badge badge-sm badge-warning">
                        No Compose/Dockerfile (Fallback)
                      </span>
                    </div>

                    <!-- Mode Toggle if both are present -->
                    <div v-if="gitInspectResult.hasCompose && gitInspectResult.hasDockerfile" class="join">
                      <button type="button" @click="gitBuildMode = 'compose'"
                        :class="['btn btn-xs join-item', gitBuildMode === 'compose' ? 'btn-primary' : 'btn-ghost bg-base-200']">
                        Use Compose
                      </button>
                      <button type="button" @click="gitBuildMode = 'dockerfile'"
                        :class="['btn btn-xs join-item', gitBuildMode === 'dockerfile' ? 'btn-primary' : 'btn-ghost bg-base-200']">
                        Use Dockerfile
                      </button>
                    </div>
                  </div>

                  <!-- Compose mode template -->
                  <div v-if="gitBuildMode === 'compose'" class="space-y-2">
                    <div class="flex items-center justify-between">
                      <label class="label text-xs font-semibold p-0">Docker Compose Template</label>
                    </div>
                    <textarea v-model="installForm.compose_template" required
                      class="textarea textarea-bordered w-full font-mono text-xs h-40"
                      placeholder="version: '3.8'&#10;services:&#10;  app:&#10;    ..."></textarea>
                  </div>
                </div>

                <!-- Default when not inspected yet -->
                <div v-else class="p-4 bg-base-200/60 rounded-xl border border-dashed border-base-300 text-center">
                  <p class="text-xs text-base-content/60">
                    <Icon name="mdi:information-outline" class="inline-block mr-1 text-primary" size="16" />
                    Click <strong>Inspect Repository</strong> above to auto-detect if this project uses <strong>Docker Compose</strong> or a <strong>Dockerfile</strong>.
                  </p>
                </div>
              </div>

              <!-- Direct Source Sub-flow -->
              <div v-if="customSource === 'direct'" class="space-y-4 pt-3 border-t border-base-300">
                <div class="flex gap-2">
                  <button type="button" @click="setDirectMode('image')"
                    :class="['btn btn-xs', directMode === 'image' ? 'btn-primary' : 'btn-ghost bg-base-100']">
                    Single Image
                  </button>
                  <button type="button" @click="setDirectMode('compose')"
                    :class="['btn btn-xs', directMode === 'compose' ? 'btn-primary' : 'btn-ghost bg-base-100']">
                    Raw Docker Compose
                  </button>
                </div>

                <!-- Image Mode -->
                <div v-if="directMode === 'image'">
                  <label class="label text-xs font-semibold">Docker Image Name</label>
                  <input v-model="installForm.image" required type="text" class="input input-bordered w-full"
                    placeholder="e.g. docker.io/library/nginx:alpine" />
                </div>

                <!-- Compose Mode -->
                <div v-if="directMode === 'compose'" class="space-y-2">
                  <label class="label text-xs font-semibold">Docker Compose Template</label>
                  <textarea v-model="installForm.compose_template" required
                    class="textarea textarea-bordered w-full font-mono text-xs h-48"
                    placeholder="version: '3.8'&#10;services:&#10;  app:&#10;    image: nginx:alpine&#10;    ports:&#10;      - &quot;8080:80&quot;"></textarea>
                </div>
              </div>
            </div>

            <!-- Persistent data (single-container apps; compose files define their own volumes) -->
            <div v-if="usesSingleContainer">
              <label class="label text-xs font-semibold">Data Folders to Keep (Optional)</label>
              <textarea v-model="volumesText" class="textarea textarea-bordered w-full font-mono text-xs h-20"
                placeholder="/app/data&#10;/app/uploads"></textarea>
              <p class="text-[10px] text-base-content/50 mt-1">
                Folders inside the container whose files must survive updates, one per line.
                <span v-if="customSource === 'direct'">Folders the image itself declares as data are added automatically.</span>
              </p>
            </div>

            <!-- Routing & Ingress Configuration -->
            <div class="space-y-4">
              <div class="flex flex-wrap items-center justify-between gap-2 border-b border-base-200 pb-2">
                <h3 class="text-sm font-semibold text-base-content">Network & Ingress Routing</h3>
                <div class="join">
                  <button type="button" @click="ingressMode = 'domain'"
                    :class="['btn btn-xs join-item gap-1', ingressMode === 'domain' ? 'btn-primary' : 'btn-ghost bg-base-200']">
                    <Icon name="mdi:web" size="14" />
                    Web Domain Proxy
                  </button>
                  <button type="button" @click="ingressMode = 'direct'"
                    :class="['btn btn-xs join-item gap-1', ingressMode === 'direct' ? 'btn-primary' : 'btn-ghost bg-base-200']">
                    <Icon name="mdi:database" size="14" />
                    Direct TCP / Database
                  </button>
                </div>
              </div>

              <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
                <div>
                  <label class="label text-xs font-semibold">App Title / Slug</label>
                  <input v-model="installForm.appName" required type="text" class="input input-bordered w-full"
                    placeholder="my-app" />
                </div>
                <div v-if="ingressMode === 'domain'">
                  <label class="label text-xs font-semibold">Proxy Domain</label>
                  <input v-model="installForm.domain" required type="text" class="input input-bordered w-full"
                    placeholder="app.example.com" />
                </div>
                <!-- Contextual Port Field -->
                <div>
                  <label class="label text-xs font-semibold">
                    <span v-if="ingressMode === 'direct'">
                      Exposed Service Port (e.g. 5432, 6379)
                    </span>
                    <span v-else-if="(customSource === 'git' && gitBuildMode === 'compose') || (customSource === 'direct' && directMode === 'compose')">
                      Web Proxy Port (in Compose)
                    </span>
                    <span v-else>
                      Container Internal Port
                    </span>
                  </label>
                  <input v-model.number="installForm.container_port" required type="number"
                    class="input input-bordered w-full"
                    :placeholder="ingressMode === 'direct' ? 'e.g. 5432, 6379, 27017' : ((customSource === 'git' && gitBuildMode === 'compose') || (customSource === 'direct' && directMode === 'compose') ? 'e.g. 8080' : 'e.g. 80')" />
                  <p class="text-[10px] text-base-content/50 mt-1">
                    <span v-if="ingressMode === 'direct'">
                      Direct host port to connect via Server IP (no Caddy web proxy)
                    </span>
                    <span v-else-if="(customSource === 'git' && gitBuildMode === 'compose') || (customSource === 'direct' && directMode === 'compose')">
                      Host port mapped in Compose that Caddy routes traffic to
                    </span>
                    <span v-else>
                      Port the application listens on inside container (e.g. 80, 3000)
                    </span>
                  </p>
                </div>
              </div>

              <!-- Port In-Use Warning -->
              <div v-if="gitInspectResult?.portInUse && ((customSource === 'git' && gitBuildMode === 'compose') || (customSource === 'direct' && directMode === 'compose'))" 
                class="alert alert-warning text-xs py-2 px-3 rounded-lg flex items-start gap-2">
                <Icon name="mdi:alert" size="16" class="flex-shrink-0 mt-0.5" />
                <span><strong>Port {{ installForm.container_port }} is currently in use</strong> on this server. Please update the port in the template above (e.g. change <code>"{{ installForm.container_port }}:..."</code> to a free port like <code>"9080:..."</code>) to avoid collision.</span>
              </div>

              <div>
                <label class="label text-xs font-semibold">Host Installation Directory</label>
                <input v-model="installForm.path" required type="text" class="input input-bordered w-full"
                  placeholder="/var/www" />
                <p class="text-[10px] text-base-content/50 mt-1">
                  Files will be deployed to: <span class="font-mono">{{ installForm.path }}/{{ ingressMode === 'domain' && installForm.domain ? installForm.domain : (installForm.appName || 'app') }}</span>
                </p>
              </div>
            </div>

            <!-- Application Variables (Only for Predefined Manifest Apps) -->
            <div v-if="slug !== 'custom' && requirements.variables && requirements.variables.length" class="space-y-4">
              <h3 class="text-sm font-semibold text-base-content border-b border-base-200 pb-2">Environment
                Configuration</h3>
              <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div v-for="variable in requirements.variables" :key="variable.key">
                  <label class="label text-xs font-semibold">
                    <span>{{ variable.prompt }}</span>
                    <span v-if="variable.required && !variable.generate" class="text-error text-[10px]">*required</span>
                  </label>

                  <select v-if="variable.type === 'select'" v-model="installForm.vars[variable.key]"
                    class="select select-bordered w-full">
                    <option v-for="opt in variable.options" :key="opt" :value="opt">{{ opt }}</option>
                  </select>

                  <input v-else :type="variable.secret ? 'password' : 'text'" v-model="installForm.vars[variable.key]"
                    :required="variable.required && !variable.generate" class="input input-bordered w-full"
                    :placeholder="variable.generate ? 'Leave empty to generate' : (variable.default || '')" />
                  <p class="text-[10px] text-base-content/50 mt-1">{{ variable.helper }}</p>
                </div>
              </div>
            </div>

            <!-- Custom Environment Variables & Profiles (For Custom Container Apps) -->
            <div v-if="slug === 'custom'" class="space-y-4">
              <div class="flex items-center justify-between border-b border-base-200 pb-2">
                <h3 class="text-sm font-semibold text-base-content flex items-center gap-2">
                  <Icon name="mdi:code-json" class="text-primary" />
                  Environment Variables (.env)
                </h3>
                <span v-if="gitInspectResult?.envExample" class="badge badge-sm badge-success gap-1">
                  <Icon name="mdi:check" size="12" /> .env.example loaded
                </span>
              </div>

              <div>
                <p class="text-xs text-base-content/60 mb-2">Define custom environment variables passed into the container stack (.env format).</p>
                <textarea v-model="installForm.env_content"
                  class="textarea textarea-bordered w-full font-mono text-xs h-32"
                  placeholder="PORT=8080&#10;DATABASE_URL=postgres://user:pass@db:5432/app&#10;SECRET_KEY=your-secret-key"></textarea>
              </div>

              <!-- Compose Profiles (Optional) -->
              <div v-if="(customSource === 'git' && gitBuildMode === 'compose') || (customSource === 'direct' && directMode === 'compose')" class="space-y-2 pt-2">
                <label class="label text-xs font-semibold p-0">Active Compose Profiles (Optional)</label>
                <div class="flex flex-wrap items-center gap-2">
                  <input v-model="installForm.profiles" type="text"
                    class="input input-sm input-bordered w-full max-w-sm"
                    placeholder="e.g. seed, worker (comma-separated)" />
                  <div v-if="detectedProfiles.length" class="flex items-center gap-1.5 text-xs text-base-content/60">
                    <span>Detected:</span>
                    <button v-for="prof in detectedProfiles" :key="prof" type="button" @click="addProfile(prof)"
                      class="badge badge-outline badge-primary hover:badge-neutral cursor-pointer text-xs">
                      + {{ prof }}
                    </button>
                  </div>
                </div>
                <p class="text-[10px] text-base-content/50">Services tagged with profiles (e.g. database seeders) will only start when listed here.</p>
              </div>
            </div>



            <!-- Submit buttons -->
            <div class="flex justify-between border-t border-base-200 pt-6">
              <nuxt-link to="/containerapps" class="btn btn-ghost">
                <Icon name="mdi:arrow-left" class="mr-2" />
                Back to Registry
              </nuxt-link>
              <button type="submit" class="btn btn-primary">
                Continue to Summary
                <Icon name="mdi:arrow-right" class="ml-2" />
              </button>
            </div>
          </form>
        </div>

        <!-- Step 2: Deployment Summary -->
        <div v-else-if="step === 2" class="card bg-base-100 shadow-xl border border-base-300 p-6 sm:p-8 space-y-6">
          <div>
            <h2 class="text-xl font-bold text-base-content">Deployment Review</h2>
            <p class="text-xs text-base-content/60 mt-1">Review the configurations before initiating Docker Compose deployment.
            </p>
          </div>

          <div class="bg-base-200 rounded-xl p-5 space-y-3 text-sm">
            <div class="grid grid-cols-3 gap-2 border-b border-base-300 pb-2">
              <span class="font-semibold text-base-content/60">Application:</span>
              <span class="col-span-2 font-medium text-base-content">
                <template v-if="slug === 'custom'">
                  <span v-if="customSource === 'git'">
                    Git ({{ gitBuildMode === 'compose' ? 'Docker Compose' : 'Dockerfile' }})
                  </span>
                  <span v-else-if="directMode === 'image'">
                    Docker Image ({{ installForm.image }})
                  </span>
                  <span v-else>
                    Custom Docker Compose
                  </span>
                </template>
                <template v-else>
                  {{ requirements.app }}
                </template>
              </span>
            </div>
            <div class="grid grid-cols-3 gap-2 border-b border-base-300 pb-2">
              <span class="font-semibold text-base-content/60">Network Ingress:</span>
              <span class="col-span-2 font-mono text-primary font-bold">
                {{ installForm.domain ? installForm.domain : `Direct TCP/IP (Port ${installForm.container_port || 'Auto'})` }}
              </span>
            </div>
            <div class="grid grid-cols-3 gap-2 border-b border-base-300 pb-2">
              <span class="font-semibold text-base-content/60">Host Directory:</span>
              <span class="col-span-2 font-mono text-base-content">
                {{ installForm.path }}/{{ installForm.domain || installForm.appName }}
              </span>
            </div>

            <div class="grid grid-cols-3 gap-2 border-b border-base-300 pb-2" v-if="installForm.container_port">
              <span class="font-semibold text-base-content/60">{{ installForm.domain ? 'Target Proxy Port:' : 'Direct Service Port:' }}</span>
              <span class="col-span-2 font-mono text-base-content">{{ installForm.container_port }}</span>
            </div>
            <div class="grid grid-cols-3 gap-2" v-if="installForm.profiles">
              <span class="font-semibold text-base-content/60">Active Profiles:</span>
              <span class="col-span-2 font-mono text-primary font-bold">{{ installForm.profiles }}</span>
            </div>
          </div>

          <div class="flex justify-between">
            <button @click="step = 1" class="btn btn-ghost">
              <Icon name="mdi:arrow-left" class="mr-2" />
              Edit Settings
            </button>
            <button @click="launchDeployment" :disabled="deploying" class="btn btn-primary btn-md sm:btn-lg">
              <span v-if="deploying" class="loading loading-spinner mr-2"></span>
              <Icon v-else name="mdi:cloud-upload" class="mr-2" />
              {{ deploying ? 'Deploying...' : 'Deploy Container' }}
            </button>
          </div>
        </div>

        <!-- Progress Dialog/Modal -->
        <dialog ref="progressModal" class="modal bg-base-300/60">
          <div class="modal-box max-w-2xl border border-base-300 shadow-2xl p-6">
            <h3 class="font-bold text-lg text-base-content border-b border-base-300 pb-3 flex items-center gap-2">
              <span v-if="deployStatus === 'installing'" class="loading loading-spinner text-primary"></span>
              <Icon v-else-if="deployStatus === 'success'" name="mdi:check-circle" class="text-success" size="24" />
              <Icon v-else name="mdi:alert-circle" class="text-error" size="24" />
              Deployment Console
            </h3>

            <p class="py-4 text-xs text-base-content/70">
              <span v-if="deployStatus === 'installing'">Performing code pull, compose template rendering, and container
                builds...</span>
              <span v-else-if="deployStatus === 'success'">Container deployed successfully!
                <template v-if="installForm.domain && !deployWarning">Its domain has been published through Caddy.</template></span>
              <span v-else>Deployment failed.See error logs below: </span>
            </p>

            <div v-if="deployWarning" class="alert alert-warning text-xs p-3 mb-2">
              <Icon name="mdi:alert" class="w-4 h-4 shrink-0" />
              <span>{{ deployWarning }}</span>
            </div>

            <!-- Steps logs console -->
            <div class="space-y-4 mt-2 max-h-80 overflow-y-auto pr-1">
              <div v-for="(s, idx) in stepsLogs" :key="idx" class="bg-base-200 border border-base-300 rounded-lg p-3">
                <div class="flex items-center justify-between border-b border-base-300 pb-1.5 mb-2">
                  <span class="text-xs font-bold text-base-content flex items-center gap-2">
                    <span class="badge badge-sm badge-outline">{{ idx + 1 }}</span>
                    {{ s.name }}
                  </span>
                  <Icon :name="s.error ? 'mdi:close-circle' : 'mdi:check-circle'"
                    :class="s.error ? 'text-error' : 'text-success'" size="18" />
                </div>

                <div v-if="s.output" class="text-left">
                  <div class="text-[10px] font-semibold text-base-content/50 mb-1">Stdout:</div>
                  <pre
                    class="bg-base-300 text-[10px] font-mono p-2 rounded max-h-32 overflow-y-auto whitespace-pre-wrap">{{ s.output }}</pre>
                </div>

                <div v-if="s.error" class="text-left mt-2">
                  <div class="text-[10px] font-semibold text-error/60 mb-1">Stderr:</div>
                  <pre
                    class="bg-error/10 border border-error/20 text-error text-[10px] font-mono p-2 rounded whitespace-pre-wrap">{{ s.error }}</pre>
                </div>
              </div>
            </div>

            <div class="modal-action border-t border-base-300 pt-4 mt-6">
              <button @click="closeProgressModal" class="btn btn-sm" :disabled="deployStatus === 'installing'">
                Close Logs
              </button>
            </div>
          </div>
        </dialog>
      </template>
    </div>
  </div>
</template>

<script setup>
const route = useRoute();
const router = useRouter();
const slug = route.params.slug;

// State Variables
const loading = ref(true);
const error = ref('');
const step = ref(1);
const ingressMode = ref('domain'); // domain, direct
const customSource = ref('git'); // git, direct
const directMode = ref('image'); // image, compose
const gitInspectLoading = ref(false);
const gitInspectError = ref('');
const gitInspectResult = ref(null);
const gitBuildMode = ref('dockerfile'); // dockerfile, compose
const detectedProfiles = ref([]);
const volumesText = ref('');
const usesSingleContainer = computed(() => slug === 'custom' &&
  (customSource.value === 'git' ? gitBuildMode.value === 'dockerfile' : directMode.value === 'image'));

const requirements = ref({});
const deploying = ref(false);
const deployStatus = ref('installing'); // installing, success, error
const deployWarning = ref('');
const stepsLogs = ref([]);
const progressModal = ref(null);

useHead({
  title: () => slug === 'custom' ? 'Deploy Custom Container' : (requirements.value?.app ? `Deploy ${requirements.value.app}` : 'Deploy Container App')
});

const installForm = ref({
  path: '/var/www',
  domain: '',
  appName: '',
  vars: {},
  deploymentMethod: 'none',
  gitRepo: '',
  gitBranch: '',
  // custom UI
  image: '',
  compose_template: '',
  container_port: 80,
  env_content: '',
  profiles: ''
});

onMounted(() => {
  loadManifestRequirements();
});

const loadManifestRequirements = async () => {
  try {
    loading.value = true;
    error.value = '';
    const res = await useNuxtApp().$axiosApi.get(`/containerapps/registry/${slug}/requirements`);
    if (res.data?.success) {
      requirements.value = res.data;

      // Auto pre-populate variables default values
      if (requirements.value.variables) {
        requirements.value.variables.forEach(v => {
          installForm.value.vars[v.key] = v.default || '';
        });
      }

      // Default domain name and app slug
      installForm.value.appName = slug === 'custom' ? 'my-container-app' : slug;
      installForm.value.domain = slug === 'custom' ? 'container.localhost' : `${slug}.localhost`;
    } else {
      throw new Error(res.data?.error || "Failed to fetch requirements");
    }
  } catch (err) {
    error.value = err.response?.data?.error || err.message || "Failed to parse registry configurations";
  } finally {
    loading.value = false;
  }
};

const inspectGitRepo = async () => {
  if (!installForm.value.gitRepo) {
    useNuxtApp().$toast?.error("Please enter a Git repository URL first");
    return;
  }
  try {
    gitInspectLoading.value = true;
    gitInspectError.value = '';
    gitInspectResult.value = null;

    const res = await useNuxtApp().$axiosApi.post('/containerapps/inspect-git', {
      gitRepo: installForm.value.gitRepo,
      gitBranch: installForm.value.gitBranch
    });

    if (res.data?.success) {
      gitInspectResult.value = res.data;
      if (res.data.hasCompose) {
        gitBuildMode.value = 'compose';
        installForm.value.compose_template = res.data.composeFile || '';
        if (res.data.detectedPort) {
          installForm.value.container_port = res.data.detectedPort;
        }
      } else if (res.data.hasDockerfile) {
        gitBuildMode.value = 'dockerfile';
        installForm.value.compose_template = '';
      } else {
        gitBuildMode.value = 'dockerfile';
      }

      if (res.data.envExample) {
        installForm.value.env_content = res.data.envExample;
      }
      if (res.data.detectedProfiles && res.data.detectedProfiles.length) {
        detectedProfiles.value = res.data.detectedProfiles;
      }
      useNuxtApp().$toast?.success("Repository inspected successfully!");
    } else {
      throw new Error(res.data?.error || "Failed to inspect repository");
    }
  } catch (err) {
    const errMsg = err.response?.data?.error || err.message || "Git inspection failed";
    gitInspectError.value = errMsg;
    useNuxtApp().$toast?.error(errMsg);
  } finally {
    gitInspectLoading.value = false;
  }
};

const setDirectMode = (mode) => {
  directMode.value = mode;
  if (mode === 'image') {
    installForm.value.container_port = 80;
  }
};

watch(customSource, (newVal) => {
  if (newVal === 'direct' && directMode.value === 'image') {
    installForm.value.container_port = 80;
  } else if (newVal === 'git' && gitInspectResult.value?.detectedPort) {
    installForm.value.container_port = gitInspectResult.value.detectedPort;
  }
});

const addProfile = (profile) => {
  const current = installForm.value.profiles ? installForm.value.profiles.split(',').map(s => s.trim()).filter(Boolean) : [];
  if (!current.includes(profile)) {
    current.push(profile);
    installForm.value.profiles = current.join(', ');
  }
};

const goToSummary = () => {
  if (ingressMode.value === 'direct') {
    installForm.value.domain = '';
  } else if (!installForm.value.domain) {
    installForm.value.domain = `${installForm.value.appName || 'app'}.localhost`;
  }

  // Sync custom deployment methods
  if (slug === 'custom') {
    if (customSource.value === 'git') {
      installForm.value.deploymentMethod = 'git';
      installForm.value.image = '';
      if (gitBuildMode.value === 'dockerfile') {
        installForm.value.compose_template = '';
      }
    } else {
      installForm.value.deploymentMethod = 'none';
      installForm.value.gitRepo = '';
      installForm.value.gitBranch = '';
      if (directMode.value === 'image') {
        installForm.value.compose_template = '';
      } else {
        installForm.value.image = '';
      }
    }
  }
  step.value = 2;
};

const launchDeployment = async () => {
  try {
    deploying.value = true;
    deployStatus.value = 'installing';
    stepsLogs.value = [];
    deployWarning.value = '';

    // Open console modal
    if (progressModal.value) {
      progressModal.value.showModal();
    }

    const payload = {
      ...installForm.value,
      volumes: usesSingleContainer.value ? volumesText.value.split('\n').map(v => v.trim()).filter(Boolean) : []
    };

    const response = await useNuxtApp().$axiosApi.post(`/containerapps/registry/${slug}/install`, payload);

    if (response.data.success) {
      deployStatus.value = 'success';
      deployWarning.value = response.data.warning || '';
      stepsLogs.value = response.data.steps || [{ name: "Docker compose deployment", output: "Container deployed successfully" }];
      useNuxtApp().$toast?.success("Container stack deployed successfully!");
    } else {
      deployStatus.value = 'error';
      stepsLogs.value = response.data.steps || [{ name: "Deployment run", error: response.data.error || "Execution error" }];
    }
  } catch (err) {
    deployStatus.value = 'error';
    const errRes = useNuxtApp().$axiosApi.getError(err);
    stepsLogs.value = errRes.steps.length ? errRes.steps : [{ name: "API run", error: errRes.error || errRes.message || "Connection refused" }];
  } finally {
    deploying.value = false;
  }
};

const closeProgressModal = () => {
  if (progressModal.value) {
    progressModal.value.close();
  }
  if (deployStatus.value === 'success') {
    // Redirect to list of applications
    router.push('/applications');
  }
};
</script>

<style scoped>
.textarea {
  resize: vertical;
}
</style>
