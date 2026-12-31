import React from "react";
import ReactDOM from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import App from "./App";
import LoginGate from "./components/LoginGate";
import { IS_NATIVE_APP } from "./config";
import "./styles.css";

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <BrowserRouter>
      {IS_NATIVE_APP ? <LoginGate><App /></LoginGate> : <App />}
    </BrowserRouter>
  </React.StrictMode>,
);
