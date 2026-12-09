require "json"

package = JSON.parse(File.read(File.join(__dir__, "package.json")))

Pod::Spec.new do |s|
  s.name         = "stream-agents-react-native"
  # CocoaPods resolves a pod given by path only at a release version: a prerelease such as the
  # package's `0.0.0-development` fails `pod install` with "could not find compatible versions".
  s.version      = package["version"].sub(/-.*\z/, "")
  s.summary      = package["description"]
  s.homepage     = package["homepage"]
  s.license      = package["license"]
  s.authors      = "Stream"

  s.platforms    = { :ios => min_ios_version_supported }
  s.source       = { :git => "https://github.com/GetStream/Agents.git", :tag => "sdk-react-native-v#{s.version}" }
  s.source_files = "ios/**/*.{h,m,mm,swift}"
  s.private_header_files = "ios/**/*.h"

  # Dictation (the composer's speech-to-text) references the Speech framework, and App Store Connect
  # requires a speech recognition usage description from every app whose binary does. It is therefore
  # only compiled into apps that opt in, through any of:
  #   - `$StreamAgentsEnableDictation = true` in the Podfile (before `use_native_modules!`)
  #   - `"stream-agents.enableDictation": "true"` in Podfile.properties.json (set by the Expo plugin)
  #   - the `STREAM_AGENTS_ENABLE_DICTATION=1` environment variable during `pod install`
  dictation_enabled =
    begin
      if defined?($StreamAgentsEnableDictation) && !$StreamAgentsEnableDictation.nil?
        $StreamAgentsEnableDictation.to_s == "true"
      elsif ENV["STREAM_AGENTS_ENABLE_DICTATION"]
        ["1", "true"].include?(ENV["STREAM_AGENTS_ENABLE_DICTATION"])
      else
        properties_path = File.join(Pod::Config.instance.installation_root.to_s, "Podfile.properties.json")
        File.exist?(properties_path) &&
          JSON.parse(File.read(properties_path))["stream-agents.enableDictation"].to_s == "true"
      end
    rescue StandardError
      false
    end

  # `StreamAgentsAgent` (the install id and tool-call sign-ins) opens sign-ins in
  # `ASWebAuthenticationSession`, which needs no usage description, so it is always compiled.
  if dictation_enabled
    s.frameworks = ["AuthenticationServices", "Speech"]
  else
    s.frameworks = "AuthenticationServices"
    s.exclude_files = ["ios/StreamAgentsDictation.h", "ios/StreamAgentsDictation.mm", "ios/StreamAgentsDictationModule.swift"]
  end

  install_modules_dependencies(s)
end
