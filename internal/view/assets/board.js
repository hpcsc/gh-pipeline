(function () {
  "use strict";

  var firstSeenAt = new WeakMap();
  var zoneNames = new Intl.DateTimeFormat(undefined, { timeZoneName: "short" });

  function twoDigits(value) {
    return value < 10 ? "0" + value : String(value);
  }

  function durationText(seconds) {
    if (seconds < 60) {
      return seconds + "s";
    }
    if (seconds < 60 * 60) {
      return Math.floor(seconds / 60) + "m " + twoDigits(seconds % 60) + "s";
    }
    return Math.floor(seconds / (60 * 60)) + "h " + twoDigits(Math.floor((seconds % (60 * 60)) / 60)) + "m";
  }

  function countDurations() {
    var now = performance.now();
    document.querySelectorAll("[data-seconds]").forEach(function (duration) {
      if (!firstSeenAt.has(duration)) {
        firstSeenAt.set(duration, now);
      }
      var seconds = Number(duration.getAttribute("data-seconds")) + Math.floor((now - firstSeenAt.get(duration)) / 1000);
      duration.textContent = durationText(seconds);
    });
  }

  function zoneNameAt(at) {
    return zoneNames.formatToParts(at).find(function (part) {
      return part.type === "timeZoneName";
    }).value;
  }

  function timeText(at) {
    return at.getFullYear() + "-" + twoDigits(at.getMonth() + 1) + "-" + twoDigits(at.getDate()) + " " +
      twoDigits(at.getHours()) + ":" + twoDigits(at.getMinutes()) + " " + zoneNameAt(at);
  }

  function showTimes() {
    document.querySelectorAll("time[datetime]").forEach(function (shown) {
      var at = new Date(shown.getAttribute("datetime"));
      if (!isNaN(at.getTime())) {
        shown.textContent = timeText(at);
      }
    });
  }

  function showConnectionLost(lost) {
    var note = document.getElementById("connection-lost");
    if (note) {
      note.hidden = !lost;
    }
  }

  countDurations();
  setInterval(countDurations, 1000);
  document.addEventListener("htmx:oobAfterSwap", countDurations);
  document.addEventListener("htmx:oobAfterSwap", showTimes);
  document.addEventListener("htmx:sseError", function () {
    showConnectionLost(true);
  });
  document.addEventListener("htmx:sseOpen", function () {
    showConnectionLost(false);
  });
  showTimes();
})();
