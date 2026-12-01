/// <reference path="./quack.d.ts" />
import quack from "quack"

quack.recipe({
  id: "starter.project",
  description: "Read the device build SDK",
  run() {
    const sdk = quack.device.shell("getprop ro.build.version.sdk").trim()
    quack.wait(1000)
    quack.log("Build SDK", { sdk })
  },
})
