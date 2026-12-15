// Shows a message as a snackbar. The native pages pass a color class, which decides its type.
export const useToaster = (message, classes = "") => {
  const type = /red|error/.test(classes) ? "error"
    : /green|success/.test(classes) ? "success"
    : /warning/.test(classes) ? "warning"
    : "info";
  // useSnackbar() uses inject(), so outside a component it needs the app's context
  const nuxtApp = useNuxtApp();
  nuxtApp.vueApp.runWithContext(() => useSnackbar().add({ type, text: message }));
};
