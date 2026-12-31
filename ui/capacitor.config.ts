import type { CapacitorConfig } from "@capacitor/cli";

// Thin client: the app bundles only the built UI (HTML/JS/CSS). It has no database, no local API
// and no data cache; every screen reads and writes the deployed backend over HTTPS.
const config: CapacitorConfig = {
  appId: "com.moneyball.app",
  appName: "Moneyball",
  webDir: "dist",
  server: {
    androidScheme: "https", // origin https://localhost (iOS uses capacitor://localhost)
    cleartext: false,
  },
  ios: { contentInset: "never", backgroundColor: "#6366f1" },
  android: { allowMixedContent: false, backgroundColor: "#6366f1" },
  plugins: {
    SplashScreen: { launchShowDuration: 0, backgroundColor: "#6366f1" },
    StatusBar: { style: "DARK", backgroundColor: "#6366f1", overlaysWebView: false },
  },
};

export default config;
