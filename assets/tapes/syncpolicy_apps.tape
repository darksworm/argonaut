# Captures the multi-app sync policy confirmation (syncpolicy_apps_raw.png).
# Selects one manual app and one auto-sync app, so the popup shows Mixed.
# Prep and post-processing: see assets/README.md
Output screenshot_discard.gif
Output syncpolicy_apps_screens.txt

Set FontSize 20
Set Width 1440
Set Height 720
Set Padding 12
Set Framerate 5
Env ARGONAUT_CONFIG "assets/tapes/demo-config.toml"

Hide
Type "./argonaut-demo"
Enter
Wait+Screen@30s /Ready/
Sleep 500ms
Type "j"
Sleep 300ms
Type " "
Sleep 300ms
Type "j"
Sleep 300ms
Type " "
Sleep 300ms
Ctrl+S
Wait+Screen@10s /Mixed/
Show
Sleep 1s
Screenshot syncpolicy_apps_raw.png
Sleep 500ms
