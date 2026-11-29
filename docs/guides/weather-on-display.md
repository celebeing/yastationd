# The weather on the Station 3's screen

The Station 3 can show the weather under its clock: the display mode **`clock_weather`** draws the
time on top and, under it, an icon of the current condition and the temperature. The speaker does
not fetch the weather itself (it reaches only the LAN): Home Assistant pushes the entity's values
to it over the ESPHome API, the way it feeds an ESPHome device's `homeassistant` sensors. How the
face is drawn: [../display-expressions.md](../display-expressions.md#the-clock-with-the-weather-orion).

Only the Station 3 has a screen for it; the Minis' four digits don't offer the mode.

## 1. The entity on the speaker

Set `weather_entity` (the web app: Configuration → Display, "Weather"; or `yastationd.conf`) to
your weather entity, for example `weather.home`. The key is shared, so set on one speaker it
reaches the others when settings are shared ([../settings.md](../settings.md)). Saving it restarts
the daemon, which starts the ESPHome API on `esphome_port` (6053) if the Bluetooth proxy has not
already. Without an entity the speaker offers no such mode.

- **A weather entity** (`weather.…`): its state is the condition (the icon), its `temperature`
  attribute the temperature.
- **A sensor** instead (`sensor.outdoor_temperature`): its state is the temperature, shown without
  an icon.
- **Your own thermometer** with the weather's icon: `weather_entity = weather.home` and
  `weather_temperature_entity = sensor.outdoor_temperature` (Advanced).

The temperature is drawn rounded, in whatever unit HA's entity uses.

## 2. The speaker in Home Assistant's ESPHome integration

HA finds the speaker over mDNS and offers it under Settings → Devices & services → Discovered
(ESPHome); accept it as is (no encryption key). Or add it by hand: Add integration → ESPHome →
`<speaker-ip>`, port 6053. If the Bluetooth proxy is on, the speaker is already there: nothing to
do.

The ESPHome device has no entities of its own (they stay on MQTT); HA links it to the speaker's MQTT
device. Nothing has to be allowed in its options: HA sends its states to any ESPHome device that
asks ("Allow the device to perform Home Assistant actions" is for something else, leave it off).

## 3. The mode

Pick **clock_weather** in the speaker's Display select in HA (or the web app). HA sends the
weather as soon as it connects and again on every change. Until then, while the entity is
`unavailable`, and 3 hours after HA's connection is lost, the face shows a dim `--°` under the
time. A condition the speaker has no picture for shows the temperature alone.

## Checking

- The speaker's log: `esphome api: home assistant states subscribed … states=2` when HA connects.
  Without that line HA has not added the speaker (step 2).
- The web app's LED tab shows the face as the screen does.
- A wrong entity id: HA sends nothing for it, the face keeps `--°`. Check the id in HA's
  Developer tools → States.
