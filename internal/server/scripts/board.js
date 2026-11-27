(function () {
  "use strict";

  var firstSeenAt = new WeakMap();

  function twoDigits(value) {
    return value < 10 ? "0" + value : String(value);
  }

  function duration(seconds) {
    if (seconds < 60) {
      return seconds + "s";
    }
    if (seconds < 60 * 60) {
      return Math.floor(seconds / 60) + "m " + twoDigits(seconds % 60) + "s";
    }
    return Math.floor(seconds / (60 * 60)) + "h " + twoDigits(Math.floor((seconds % (60 * 60)) / 60)) + "m";
  }

  function countRunTimes() {
    var now = performance.now();
    document.querySelectorAll("[data-seconds]").forEach(function (runTime) {
      if (!firstSeenAt.has(runTime)) {
        firstSeenAt.set(runTime, now);
      }
      var seconds = Number(runTime.getAttribute("data-seconds")) + Math.floor((now - firstSeenAt.get(runTime)) / 1000);
      runTime.textContent = duration(seconds);
    });
  }

  function showConnectionLost(lost) {
    var note = document.getElementById("connection-lost");
    if (note) {
      note.hidden = !lost;
    }
  }

  countRunTimes();
  setInterval(countRunTimes, 1000);
  document.addEventListener("htmx:oobAfterSwap", countRunTimes);
  document.addEventListener("htmx:sseError", function () {
    showConnectionLost(true);
  });
  document.addEventListener("htmx:sseOpen", function () {
    showConnectionLost(false);
  });
})();
