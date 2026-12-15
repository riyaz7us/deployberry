export default defineNuxtPlugin((nuxtApp) => {
  // useSnackbar() uses inject(), so outside a component it needs the app's context
  const notify = (message) => nuxtApp.vueApp.runWithContext(() => useSnackbar().add(message));

  //Get logged In User
  let getUser = () => {
    let token = localStorage.getItem("token");
    if (!token) {
      //console.log("No Token");
      return false;
    }
    return nuxtApp.$api.get("/logged-in").then(
      (res) => {
        useAuthStore().setUser(res.data);
        return true;
      },
      (err) => {
        //Remove Token If Unauthorized
        if (err.response?.status == 401 || err.status == 401) {
          localStorage.removeItem("token");
          return false;
        }
        return false;
      },
    );
  };

  //Universal Auth Guard
  let checkLogin = (softCheck = false) => {
    return new Promise(async (resolve, reject) => {
      let token = localStorage.getItem("token");
      if (!token) {
        reject("Logged Out");
      }
      let loggedIn = useAuthStore().user;
      if (!loggedIn) {
        const user = await getUser();
        user ? resolve("Logged In") : reject("Logged Out");
      } else {
        resolve("logged In");
      }
    });
  };

  //Login User
  let login = (user, pass) => {
    return new Promise((resolve, reject) => {
      nuxtApp.$api
        .post("/login", {
          username: user,
          password: pass,
        })
        .then(
          async (res) => {
            //console.log("token",res.data.success.token);
            localStorage.setItem("token", res.data.token);
            getUser();
            resolve(res);
          },
          (err) => {
            reject(createError("Error Logging In: " + err));
            notify({
              type: "error",
              text: err.response?.status === 401 ? "Please check your username and password." : "Could not log in. Please try again.",
            });
          },
        );
    });
  };
  let logout = () => {
    navigateTo("/login");
    localStorage.removeItem("token");
    useAuthStore().setUser(null);
    notify({ type: "info", text: "Logged out" });
  };
  return {
    provide: {
      login,
      getUser,
      checkLogin,
      logout,
    },
  };
});
