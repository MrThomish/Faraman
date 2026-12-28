// Tells the reader that the page is getting old. Planier works without it.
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
