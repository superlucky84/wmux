class Wmux < Formula
  desc "Control tower for AI agent CLI sessions in tmux"
  homepage "https://github.com/superlucky84/wmux"
  version "0.1.0"
  license "MIT"

  depends_on :macos
  depends_on "tmux"

  on_macos do
    on_arm do
      url "https://github.com/superlucky84/wmux/releases/download/v0.1.0/wmux_0.1.0_darwin_arm64.tar.gz"
      sha256 "be2a460a2ad68aa7482e84ec7e4dda41cc8e1f5c5844bcaaf47f017617ab3581"
    end
    on_intel do
      url "https://github.com/superlucky84/wmux/releases/download/v0.1.0/wmux_0.1.0_darwin_amd64.tar.gz"
      sha256 "88bfdd5b4bc8602e27073e186cf38459637a8a5c6cd9e73a8a5aabf61895ed5c"
    end
  end

  def install
    bin.install "wmux"
  end

  def caveats
    <<~EOS
      Start the control daemon (launchd):  brew services start wmux
      Check tmux, the agent CLIs and their logins:  wmux setup
      Add the tmux popup key (prefix + F12 by default):  wmux keys install
      wmux never edits your tmux or agent CLI configuration files.
    EOS
  end

  service do
    run [opt_bin/"wmux", "daemon", "run"]
    environment_variables PATH: std_service_path_env
    keep_alive true
    log_path var/"log/wmux.log"
    error_log_path var/"log/wmux.log"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/wmux version --short")
  end
end
