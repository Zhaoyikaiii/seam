cask "deskflow-go" do
  version "0.2.2"
  sha256 "78583e224c5e6ee9f1c1de798db9787a9ea5864dfe0fe152165b8b9579ec1d64"

  url "https://github.com/Zhaoyikaiii/deskflow-go/releases/download/v#{version}/DeskflowGo-#{version}-macOS-arm64.zip"
  name "Deskflow Go"
  desc "Cross-platform peripheral routing and sharing tool for mouse, keyboard, and LAN audio"
  homepage "https://github.com/Zhaoyikaiii/deskflow-go"

  depends_on macos: ">= :monterey"
  depends_on arch: :arm64

  app "Deskflow Go.app"

  zap trash: [
    "~/Library/Application Support/Deskflow Go",
  ]
end
