import { runDesktopStorageMigration } from "./lib/desktopStorageMigration";
import { installClientLogCapture, startClientLogSending } from "./lib/clientLogCapture";
import { installCopyDebug } from "./copyDebug";

// Console and window-error capture for the read_logs peer tool. Installed once,
// before any app code runs, so startup output is captured too. It loads no app
// module, so it is safe ahead of the storage migration below.
installClientLogCapture();
installCopyDebug();

// Called after the bootstrap module loads, from every path that renders the app.
// Starts sending the captured console output (the app modules load only now),
// then registers the app-shell service worker, production builds only.
function registerServiceWorkerInProd() {
  void startClientLogSending();
  if (import.meta.env.PROD) {
    void import("./lib/serviceWorker").then(({ registerServiceWorker }) => {
      void registerServiceWorker();
    });
  }
}

runDesktopStorageMigration().then(
  (render) => {
    if (render) {
      void import("./bootstrap").then(registerServiceWorkerInProd);
    }
  },
  (err) => {
    console.error("[storage-migration] crashed; loading app without it:", err);
    void import("./bootstrap").then(registerServiceWorkerInProd);
  },
);
