cask "seam" do
  version "0.3.2"
  sha256 "0d9ed3810aec0eea667d74b2dec3768bfde70d6c7911fa905589875c8fdfec9b"

  url "https://github.com/Zhaoyikaiii/seam/releases/download/v#{version}/Seam-#{version}-macOS-arm64.zip"
  name "Seam"
  desc "Cross-platform peripheral routing and sharing tool for mouse, keyboard, touchpad gestures, and LAN audio"
  homepage "https://github.com/Zhaoyikaiii/seam"

  depends_on macos: ">= :monterey"
  depends_on arch: :arm64

  app "Seam.app"

  zap trash: [
    "~/Library/Application Support/Seam",
  ]
end
