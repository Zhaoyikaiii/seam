cask "deskflow-go" do
  version "0.2.1"
  sha256 "6686993ea18efa9968dfc56fd7f44f8909c61496302d53b6e6bd437ebd983aa3"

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
