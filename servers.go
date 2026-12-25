package main

// this handles the bots server browser features
// via components v2

import (
    "github.com/bwmarrin/discordgo"

    "encoding/json"
    "errors"
    "fmt"
    "log"
    "net"
    "net/http"
    "regexp"
    "slices"
    "strconv"
    "strings"
    "sync"
    "time"
)

// the channel to put the persistent server browser in
const server_board_channel string = "1581763947281776710"

// how often the server list gets fetched and the board is updated
// since this is hitting our own server there shouldnt be much worry
// about hammering it
const server_list_interval time.Duration = 2 * time.Minute

// servers per browser page
const servers_per_page int = 5

type MasterServer struct {
    Hostname   string `json:"hostname"`
    Clients    int    `json:"clients"` // real players only
    Bots       int    `json:"bots"` // clankers go here instead
    MaxClients int    `json:"sv_maxclients"`
    Map        string `json:"mapname_display"`
    Mode       string `json:"gametype_display"`
    IP         string `json:"ip"`
    Port       int    `json:"port"`
}

var server_list struct {
    sync.Mutex
    servers []MasterServer
    fetched time.Time
}

func fetch_master_servers() ([]MasterServer, error) {
    client := http.Client{Timeout: 10 * time.Second}
    r, err := client.Get("https://master." + base_url + "v1/servers/iw4x?protocol=153")
    if err != nil {
        return nil, err
    }
    defer r.Body.Close()

    if r.StatusCode != http.StatusOK {
        return nil, fmt.Errorf("%s", r.Status)
    }

    var response struct { Servers []MasterServer `json:"servers"` }
    if err := json.NewDecoder(r.Body).Decode(&response); err != nil {
        return nil, err
    }

    return response.Servers, nil
}

// this is input we cannot trust from server owners, this strips it a bit
// color codes are stripped and markdown is escaped so server owners cant fuck with
// the formatting or link anything
var color_codes = regexp.MustCompile(`\^.`)
var markdown = regexp.MustCompile("[\\\\*_~`|<>#\\[\\]():./-]")

func clean(text string) (string) {
    text = strings.Join(strings.Fields(color_codes.ReplaceAllString(text, "")), " ")
    return markdown.ReplaceAllString(text, `\$0`)
}

// this creates one server browser page, each server gets a join button beside it and
// when theres >1 page of servers itll add nav buttons
func build_server_list(servers []MasterServer, fetched time.Time, page int) ([]discordgo.MessageComponent) {
    total := 0
    var populated []MasterServer
    for _, server := range servers {
        total += server.Clients
        if server.Clients > 0 && net.ParseIP(server.IP) != nil {
            populated = append(populated, server)
        }
    }
    slices.SortStableFunc(populated, func(a, b MasterServer) int { return b.Clients - a.Clients })

    pages := max(1, (len(populated) + servers_per_page - 1) / servers_per_page)
    page = min(max(page, 0), pages - 1) // possible that the list isnt as big as it was prior

    // <t:unix:R> renders as "x minutes ago"
    // discord should also keeep this up to date all by its big boy self
    parts := []discordgo.MessageComponent {
        discordgo.TextDisplay { Content: fmt.Sprintf("## Top IW4x Servers\n**%d** players on **%d** servers · **Updated:** <t:%d:R>", total, len(populated), fetched.Unix()) },
        discordgo.Separator {},
    }

    for _, server := range populated[page * servers_per_page : min((page + 1) * servers_per_page, len(populated))] {
        players := fmt.Sprintf("%d/%d", server.Clients, server.MaxClients)
        if server.Bots > 0 {
            players += fmt.Sprintf(" (+%d bots)", server.Bots)
        }

        parts = append(parts, discordgo.Section {
            Components: []discordgo.MessageComponent {
                discordgo.TextDisplay { Content: fmt.Sprintf("### %s\n**Players:** %s · **Map:** %s · **Mode:** %s",
                    clean(server.Hostname), players, clean(server.Map), clean(server.Mode)) },
            },
            Accessory: discordgo.Button {
                Label: "Join Server", Style: discordgo.SecondaryButton,
                CustomID: "servers_join:" + net.JoinHostPort(server.IP, strconv.Itoa(server.Port)),
            },
        })
    }

    if len(populated) == 0 {
        parts = append(parts, discordgo.TextDisplay { Content: "Nobody is playing right now." })
    }

    if pages > 1 {
        parts = append(parts, discordgo.Separator {}, discordgo.ActionsRow { Components: []discordgo.MessageComponent {
            discordgo.Button { Label: "Previous", Style: discordgo.SecondaryButton, CustomID: fmt.Sprintf("servers_page:%d", page - 1), Disabled: page == 0 },
            discordgo.Button { Label: fmt.Sprintf("Page %d/%d", page + 1, pages), Style: discordgo.SecondaryButton, CustomID: "servers_page_label", Disabled: true },
            discordgo.Button { Label: "Next", Style: discordgo.SecondaryButton, CustomID: fmt.Sprintf("servers_page:%d", page + 1), Disabled: page == pages - 1 },
        } })
    }

    color := 0x0ff00
    return []discordgo.MessageComponent { discordgo.Container { AccentColor: &color, Components: parts } }
}

func server_list_response(page int) (*discordgo.InteractionResponseData) {
    server_list.Lock()
    servers, fetched := server_list.servers, server_list.fetched
    server_list.Unlock()

    if fetched.IsZero() {
        return &discordgo.InteractionResponseData {
            Embeds: build_embeds("Something went wrong!", "Failed to fetch information, please try again later."),
            Flags: discordgo.MessageFlagsEphemeral,
        }
    }

    return &discordgo.InteractionResponseData {
        Components: build_server_list(servers, fetched, page),
        Flags: discordgo.MessageFlagsIsComponentsV2,
        AllowedMentions: &discordgo.MessageAllowedMentions {}, // no pings from hostnames
    }
}

func respond_servers(s *discordgo.Session, i *discordgo.InteractionCreate) (error) {
    return respond(s, i, server_list_response(0))
}

func handle_server_button(s *discordgo.Session, i *discordgo.InteractionCreate) {
    id := i.MessageComponentData().CustomID
    var err error

    switch {
    case strings.HasPrefix(id, "servers_join:"):
        // discord will only let us use http(s) links so iw4x:// cant work here
        // this is a tempfix until we set up something on the master to practically
        // redirect to iw4x from a website
        // faceitcoded
        address := strings.TrimPrefix(id, "servers_join:")
        err = respond(s, i, &discordgo.InteractionResponseData {
            Content: "Paste this into your browser or the Run dialog (Win+R) to launch IW4x and join:\n```\niw4x://" + address +
                "\n```\nOr, in game, open the console (the key under **esc**) and enter:\n```\nconnect " + address + "\n```",
            Flags: discordgo.MessageFlagsEphemeral,
        })

    case strings.HasPrefix(id, "servers_page:"):
        page, _ := strconv.Atoi(strings.TrimPrefix(id, "servers_page:"))
        data := server_list_response(page)

        // if we let the "real" message change when someone clicks buttons
        // itll change for everyone so just create a private one
        // for a user when they click a button once
        response := discordgo.InteractionResponseUpdateMessage
        if i.Message.Flags & discordgo.MessageFlagsEphemeral == 0 {
            response = discordgo.InteractionResponseChannelMessageWithSource
            data.Flags |= discordgo.MessageFlagsEphemeral
        }
        err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse { Type: response, Data: data })
    }

    if err != nil {
        log.Print("iw4x-discord-bot: failed to respond to button '" + id + "': ", err)
    }
}

func update_board(s *discordgo.Session, id string, components []discordgo.MessageComponent) (string) {
    if id != "" {
        _, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit {
            Channel: server_board_channel, ID: id, Components: &components,
            Flags: discordgo.MessageFlagsIsComponentsV2, AllowedMentions: &discordgo.MessageAllowedMentions {},
        })

        var rest_err *discordgo.RESTError
        if err == nil || !errors.As(err, &rest_err) || rest_err.Response.StatusCode != http.StatusNotFound {
            if err != nil {
                log.Print("iw4x-discord-bot: failed to edit server board: ", err)
            }
            return id
        }
    }

    message, err := s.ChannelMessageSendComplex(server_board_channel, &discordgo.MessageSend {
        Components: components,
        Flags: discordgo.MessageFlagsIsComponentsV2, AllowedMentions: &discordgo.MessageAllowedMentions {},
    })
    if err != nil {
        log.Print("iw4x-discord-bot: failed to post server board: ", err)
        return id
    }

    return message.ID
}

// this should never return and is run by main
func run_server_list(s *discordgo.Session) {
    // if this isnt the first run theres already a server browser post so
    // just reuse it
    var board_id string
    if server_board_channel != "" {
        if messages, err := s.ChannelMessages(server_board_channel, 20, "", "", ""); err == nil {
            for _, message := range messages {
                if message.Author.ID == s.State.User.ID {
                    board_id = message.ID
                    break
                }
            }
        }
    }

    for {
        servers, err := fetch_master_servers()
        if err != nil {
            log.Print("iw4x-discord-bot: failed to fetch server list: ", err)
        } else {
            fetched := time.Now()
            server_list.Lock()
            server_list.servers, server_list.fetched = servers, fetched
            server_list.Unlock()

            if server_board_channel != "" {
                board_id = update_board(s, board_id, build_server_list(servers, fetched, 0))
            }
        }

        time.Sleep(server_list_interval)
    }
}
