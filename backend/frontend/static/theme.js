// Applies the saved theme before first paint. A separate file (not an inline <script>)
// so the Content-Security-Policy can forbid inline scripts.
try {
  document.documentElement.classList.toggle("dark", (localStorage.getItem("theme") || "dark") === "dark");
} catch (e) {
  document.documentElement.classList.add("dark");
}
