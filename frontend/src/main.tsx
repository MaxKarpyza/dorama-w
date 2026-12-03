import { createRoot } from "react-dom/client";
import App from "./App";
import { ToastProvider } from "./components";
import { isAndroid } from "./platform";
import "./styles.css";

// На Android долгий тап открывает системное меню выделения текста — гасим его.
if (isAndroid() || window.matchMedia("(pointer: coarse)").matches) {
  document.addEventListener("contextmenu", (e) => e.preventDefault());
}

const container = document.getElementById("root");
if (container) {
  createRoot(container).render(
    <ToastProvider>
      <App />
    </ToastProvider>,
  );
}
