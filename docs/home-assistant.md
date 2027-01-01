# Home Assistant

iowncloud has no Home Assistant integration of its own, but its notifications and one-time
links are enough for automations. The example below starts the backup when the iPhone goes on
the charger at night: HA keeps the start link from the latest reminder, posts it when charging
starts, and pushes "enter your passcode" to the phone.

1. **Helper.** Create a text helper `input_text.iowncloud_link_anna` (*Settings → Devices &
   services → Helpers*).
2. **Channel.** In iowncloud under *Alerts*, add a channel with this URL. Use your own Home
   Assistant address and a webhook ID that is hard to guess:

   ```
   generic+http://homeassistant.local:8123/api/webhook/iowncloud-CHANGE-ME?template=json
   ```

   iowncloud now posts every reminder and result to Home Assistant as JSON (`title`, `message`).
   A reminder's message ends with `Back up now: http://<server>/go/<token>`. That link works once
   and expires after 12 hours.
3. **REST command** in `configuration.yaml`. Use the *server address* from iowncloud's
   *Settings*:

   ```yaml
   rest_command:
     iowncloud_start:
       url: "http://192.168.1.10:8080/go/{{ token }}"
       method: POST
   ```

4. **Automation: keep the newest link.**

   ```yaml
   alias: iowncloud - keep the start link
   triggers:
     - trigger: webhook
       webhook_id: iowncloud-CHANGE-ME
       allowed_methods: [POST]
       local_only: true
   variables:
     title: "{{ trigger.json.title | default('') }}"
     token: "{{ trigger.json.message | default('') | regex_findall('/go/([A-Za-z0-9_-]{32})') | first | default('') }}"
   conditions:
     - "{{ title.startswith('📱 Time to back up') and 'Anna' in title and token != '' }}"
   actions:
     - action: input_text.set_value
       target: { entity_id: input_text.iowncloud_link_anna }
       data: { value: "{{ token }}" }
   ```

5. **Automation: back up when charging at night.**

   ```yaml
   alias: iowncloud - back up when charging at night
   triggers:
     - trigger: state
       entity_id: sensor.annas_iphone_battery_state
       from: Not Charging
       to: Charging
   conditions:
     - condition: time
       after: "21:00:00"
       before: "02:00:00"
     - condition: state
       entity_id: sensor.annas_iphone_ssid
       state: Home-WiFi
     - "{{ states('input_text.iowncloud_link_anna') | length == 32 }}"
     - "{{ now() - states.input_text.iowncloud_link_anna.last_changed < timedelta(hours=12) }}"
   actions:
     - variables:
         token: "{{ states('input_text.iowncloud_link_anna') }}"
     - action: input_text.set_value   # a link works only once
       target: { entity_id: input_text.iowncloud_link_anna }
       data: { value: "" }
     - action: rest_command.iowncloud_start
       data: { token: "{{ token }}" }
       response_variable: r
     - if: "{{ r.status == 200 }}"
       then:
         - action: notify.mobile_app_annas_iphone
           data:
             title: iPhone backup
             message: Backup started. Enter your passcode within a minute.
             data: { push: { interruption-level: time-sensitive } }
   mode: queued
   ```

Things to get right:

- **Timing.** Give the device an iowncloud reminder window that ends before the charging window
  starts, so a fresh link is waiting when the phone goes on the charger.
- **Notification language.** The automation matches the English titles, so keep iowncloud's
  notification language on English.
- **Several devices.** Use one helper per device, and in the first automation map the device
  name in the title to its helper.
- **The first full backup.** It can take many hours, and it only succeeds when the phone stays
  on the charger and on Wi-Fi until it's done. A full backup that breaks off starts again from
  the beginning.
