// Tells the reader that the page is getting old, and remembers which lists of
// the menu are unfolded. Faraman works without it.
"use strict";
{
  const limit = Number(document.body.dataset.stale);
  const message = document.querySelector("#stale p");
  if (limit && message) {
    const loaded = Date.now();
    const check = () => {
      if (Date.now() - loaded >= limit) message.hidden = false;
    };
    // A sleeping tab delays timers, so its return is checked as well.
    setTimeout(check, limit);
    document.addEventListener("visibilitychange", check);
    // A page taken back from the browser history is old from the start.
    addEventListener("pageshow", (event) => {
      if (event.persisted) check();
    });
  }
}
{
  // The server reads this cookie, so that the menu does not move while loading.
  const read = () => {
    const found = document.cookie.split("; ").find((c) => c.startsWith("faraman-menu="));
    return new Set(found ? found.slice(found.indexOf("=") + 1).split(".").filter(Boolean) : []);
  };
  for (const list of document.querySelectorAll(".menu details")) {
    // A key press on the name is a click as well. It comes before the change.
    list.querySelector("summary").addEventListener("click", () => {
      const open = read();
      if (list.open) open.delete(list.dataset.source);
      else open.add(list.dataset.source);
      const secure = location.protocol === "https:" ? "; Secure" : "";
      document.cookie = `faraman-menu=${[...open].join(".")}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
    });
  }
}
