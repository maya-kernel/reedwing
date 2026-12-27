package keeper

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/maya-kernel/reedwing/internal/releases"
)

// The parts that can be updated, which are also the names of their shared folders.
const (
	Lavalink = "lavalink"
	Plugin   = "youtube-plugin"
	Cipher   = "yt-cipher"
	Tidal    = "hifi-api"
)

const (
	// LavalinkFile and PluginFile are the names Reedwing saves new versions under.
	LavalinkFile = "Lavalink.jar"
	PluginFile   = "youtube-plugin.jar"
	// CipherFile is yt-cipher itself, in its folder.
	CipherFile = "server"

	lavalinkImageFolder = "/opt/Lavalink"
	pluginImageFolder   = "/opt/youtube-plugin"
	cipherImageFolder   = "/app"
)

// program is what a container is for.
type program struct {
	// included are the versions in the image.
	included Versions
	launch   func(versions Versions) startup
}

// startup says how to start a program.
type startup struct {
	program     string
	arguments   []string
	folder      string
	environment []string
}

// Open prepares the keeper of a container. The images say in their environment which
// versions they have.
func Open(name, sharedFolder string) (*Keeper, error) {
	switch name {
	case Lavalink:
		included, err := includedVersions(map[string]string{
			Lavalink: "INCLUDED_LAVALINK", Plugin: "INCLUDED_YOUTUBE_PLUGIN",
		})
		return newKeeper(sharedFolder, lavalinkProgram(sharedFolder, included)), err
	case Cipher:
		included, err := includedVersions(map[string]string{Cipher: "INCLUDED_YT_CIPHER"})
		return newKeeper(sharedFolder, cipherProgram(sharedFolder, included)), err
	default:
		return nil, fmt.Errorf("there is no program called %q", name)
	}
}

func includedVersions(variables map[string]string) (Versions, error) {
	versions := Versions{}
	for part, variable := range variables {
		version := os.Getenv(variable)
		if !releases.IsNumbered(version) {
			return nil, fmt.Errorf("%s must be the version in the image", variable)
		}
		versions[part] = version
	}
	return versions, nil
}

func lavalinkProgram(sharedFolder string, included Versions) program {
	return program{included: included, launch: func(versions Versions) startup {
		lavalinkFolder, pluginFolder := lavalinkImageFolder, pluginImageFolder
		if version := versions[Lavalink]; version != included[Lavalink] {
			lavalinkFolder = filepath.Join(sharedFolder, Lavalink, version)
		}
		if version := versions[Plugin]; version != included[Plugin] {
			pluginFolder = filepath.Join(sharedFolder, Plugin, version)
		}
		return startup{
			program: "java",
			arguments: []string{
				"--sun-misc-unsafe-memory-access=allow", "--enable-native-access=ALL-UNNAMED",
				"-jar", filepath.Join(lavalinkFolder, LavalinkFile),
			},
			// Its settings are there.
			folder:      lavalinkImageFolder,
			environment: []string{"LAVALINK_PLUGINSDIR=" + pluginFolder},
		}
	}}
}

func cipherProgram(sharedFolder string, included Versions) program {
	return program{included: included, launch: func(versions Versions) startup {
		folder := cipherImageFolder
		if version := versions[Cipher]; version != included[Cipher] {
			folder = filepath.Join(sharedFolder, Cipher, version)
		}
		return startup{program: filepath.Join(folder, CipherFile), folder: folder}
	}}
}
