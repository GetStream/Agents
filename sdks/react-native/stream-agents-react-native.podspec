require "json"
require "pathname"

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
  # The protocols in `ios/interfaces/include` stay public so the Swift sources can conform to them.
  # They import only Foundation.
  s.private_header_files = "ios/*.h"

  # Dictation (the composer's speech-to-text) references the Speech framework, and App Store Connect
  # requires a speech recognition usage description from every app whose binary does. It is therefore
  # only compiled into apps that opt in, through any of:
  #   - `$StreamAgentsEnableDictation = true` in the Podfile (before `use_native_modules!`)
  #   - `"stream-agents.enableDictation": "true"` in Podfile.properties.json (set by the Expo plugin)
  #   - the `STREAM_AGENTS_ENABLE_DICTATION=1` environment variable during `pod install`
  #   - `"stream-agents": { "enableDictation": true }` in the app's package.json, which Swift Package
  #     Manager builds read as well (see Package.swift)
  podfile_dictation_enabled =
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

  # The app's package.json is the closest one above the Podfile that has a `stream-agents` section.
  package_json_dictation_enabled =
    begin
      directory = Pathname.new(Pod::Config.instance.installation_root.to_s).expand_path
      config = nil
      until config || directory.root?
        package_json = directory + "package.json"
        config = JSON.parse(package_json.read)["stream-agents"] if package_json.file?
        config = nil unless config.is_a?(Hash)
        directory = directory.parent
      end
      config ? config["enableDictation"] == true : false
    rescue StandardError
      false
    end

  dictation_enabled = podfile_dictation_enabled || package_json_dictation_enabled

  # `StreamAgentsAgent` (the install id and tool-call sign-ins) opens sign-ins in
  # `ASWebAuthenticationSession`, which needs no usage description, so it is always compiled.
  # `StreamAgentsCameraFrames` (what the agent sees through the call's camera) reads the camera
  # track that Stream Video's WebRTC holds, so it is compiled only into apps that have it.
  camera_frames_enabled =
    begin
      root = Pod::Config.instance.installation_root.to_s
      script = "try { process.stdout.write(require.resolve('@stream-io/react-native-webrtc/package.json', { paths: [process.argv[1]] })) } catch (e) {}"
      !IO.popen(["node", "-e", script, root], err: File::NULL, &:read).to_s.strip.empty?
    rescue StandardError
      false
    end

  excluded = []
  if dictation_enabled
    s.frameworks = ["AuthenticationServices", "Speech"]
  else
    s.frameworks = "AuthenticationServices"
    excluded += ["ios/StreamAgentsDictation.h", "ios/StreamAgentsDictation.mm", "ios/StreamAgentsDictationModule.swift"]
  end
  if camera_frames_enabled
    s.dependency "stream-react-native-webrtc"
  else
    excluded += ["ios/StreamAgentsCameraFrames.h", "ios/StreamAgentsCameraFrames.mm"]
  end
  s.exclude_files = excluded unless excluded.empty?

  install_modules_dependencies(s)
end
