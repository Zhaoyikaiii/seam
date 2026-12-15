cask "seam" do
  version "0.3.1"
  sha256 "eb5ec4743bc6644db7d5ec6d07cd482f848b80d88056648191497ed8f408c4a2"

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
