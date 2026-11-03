Pod::Spec.new do |s|
  s.name             = 'kodama_passkeys'
  s.version          = '0.1.0'
  s.summary          = 'Passkeys for the Kodama apps on iOS and macOS.'
  s.homepage         = 'https://kodama.house'
  s.license          = { :type => 'Proprietary' }
  s.author           = { 'Aenima Labs' => 'hello@aenimalabs.com' }
  s.source           = { :path => '.' }
  s.source_files     = 'kodama_passkeys/Sources/kodama_passkeys/**/*.swift'
  s.ios.dependency 'Flutter'
  s.osx.dependency 'FlutterMacOS'
  s.ios.deployment_target = '15.0'
  s.osx.deployment_target = '12.0'
  s.frameworks       = 'AuthenticationServices'
  s.swift_version    = '5.0'
end
