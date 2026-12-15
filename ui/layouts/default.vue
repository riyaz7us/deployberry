<template>
  <main class="min-h-screen bg-base-100 text-base-content">
    <header
      class="text-base-content flex justify-between items-center p-3 border-b border-base-200 bg-base-100/80 backdrop-blur-md sticky top-0 z-40">
      <div class="flex items-center gap-2 mr-auto py-1">
        <button class="btn btn-ghost btn-sm lg:hidden p-1 min-h-0 h-auto" @click="navdrawer = !navdrawer"
          aria-label="Toggle navigation menu">
          <Icon name="mdi:menu" class="text-2xl" />
        </button>
        <img @click="navigateTo('/')" class="cursor-pointer" src="/newlogo.svg" width="160" alt="Logo" />
      </div>
      <div class="flex gap-2 items-center">
        <button class="btn btn-outline btn-xs flex items-center gap-2" v-if="!home" @click="goBack()">
          <Icon name="mdi:arrow-left" /> Back
        </button>
        <Icon name="mdi:palette" @click="changeColor()"
          class="text-2xl cursor-pointer text-primary hover:scale-110 transition-transform" />
        <Icon name="mdi:power" class="text-2xl cursor-pointer hover:scale-110 transition-transform text-error"
          @click="useNuxtApp().$logout()" />
      </div>
    </header>
    <div class="flex flex-col lg:grid lg:grid-cols-12 min-h-[calc(100vh-60px)]">
      <!-- Sidebar Desktop -->
      <div class="hidden lg:block lg:col-span-2 border-r border-base-200 bg-base-100/50 backdrop-blur-sm">
        <ul class="menu p-4 space-y-1 text-base-content">
          <li v-for="link in navLinks" :key="link.name">
            <NuxtLink :to="link.url" class="flex items-center gap-3 py-2 px-3 rounded-lg"
              active-class="active bg-primary text-primary-content font-medium">
              <Icon :name="link.icon" size="24" />
              <span>{{ link.name }}</span>
            </NuxtLink>
          </li>
        </ul>
      </div>

      <!-- Mobile Sidebar Drawer (Overlay) -->
      <Transition name="drawer-slide">
        <div v-if="navdrawer" class="lg:hidden fixed inset-0 z-50 flex">
          <!-- Overlay backdrop -->
          <div class="fixed inset-0 bg-black/60 backdrop-blur-xs transition-opacity duration-300"
            @click="navdrawer = false"></div>
          <!-- Sidebar content drawer -->
          <div
            class="relative flex flex-col w-72 max-w-[80vw] h-full bg-base-100 p-4 shadow-2xl border-r border-base-200 transition-transform duration-300 ease-out">
            <div class="flex items-center justify-between mb-6 pb-4 border-b border-base-200">
              <img @click="navigateTo('/'); navdrawer = false" class="cursor-pointer" src="/newlogo.svg" width="130"
                alt="Logo" />
              <button class="btn btn-ghost btn-sm p-1" @click="navdrawer = false" aria-label="Close menu">
                <Icon name="mdi:close" class="text-2xl" />
              </button>
            </div>
            <ul class="menu space-y-1 text-base-content overflow-y-auto flex-1">
              <li v-for="link in navLinks" :key="link.name">
                <NuxtLink :to="link.url" @click="navdrawer = false"
                  class="flex items-center gap-3 py-3 px-4 rounded-lg hover:bg-base-200"
                  active-class="active bg-primary text-primary-content font-medium">
                  <Icon :name="link.icon" size="24" />
                  <span>{{ link.name }}</span>
                </NuxtLink>
              </li>
            </ul>
          </div>
        </div>
      </Transition>

      <!-- Main Content -->
      <div class="col-span-12 lg:col-span-10 min-h-0">
        <slot />
      </div>
    </div>
  </main>
</template>
<script setup>
const route = useRoute();
const home = computed(() => route.path == "/");
// Defined in app.config.ts, where layers can add entries
const navLinks = [...useAppConfig().nav].sort((a, b) => a.order - b.order);
const navdrawer = ref(false);

// DaisyUI themes that the palette button cycles through; the first is the default
const themes = ["night", "luxury", "sunset", "dracula", "silk", "lemonade", "cupcake"];
const themeIndex = ref(0);

function applyTheme(index) {
  themeIndex.value = index;
  document.documentElement.setAttribute("data-theme", themes[index]);
}

function changeColor() {
  applyTheme((themeIndex.value + 1) % themes.length);
  localStorage.setItem("daisyui-theme", themes[themeIndex.value]);
}

onMounted(() => {
  applyTheme(Math.max(themes.indexOf(localStorage.getItem("daisyui-theme")), 0));
});

function goBack() {
  useRouter().back();
}
</script>
<style lang="scss">
/* Drawer slide transitions */
.drawer-slide-enter-active,
.drawer-slide-leave-active {
  transition: opacity 0.3s ease;

  .relative {
    transition: transform 0.3s ease-out;
  }
}

.drawer-slide-enter-from,
.drawer-slide-leave-to {
  opacity: 0;

  .relative {
    transform: translateX(-100%);
  }
}

</style>
