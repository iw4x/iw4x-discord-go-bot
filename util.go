package main

// this is a "utility" file for various internal functions
// if you're looking for the bot commands, check commands.go

import (
    "github.com/bwmarrin/discordgo"

    "time"
    "io"
    "net/http"
    "encoding/json"
    "log"
    "strconv"
    "slices"
    "fmt"
)

// the information the stats portion of the master server can return, at the top of the file for easy modifications
type MasterStats struct {
    Players  int `json:"players"`
    Servers  int `json:"servers"`
    Bots     int `json:"bots"`
    Capacity int `json:"slots"`
}

// the player counts the x64 platform returns
type X64Population struct {
    Online    int            `json:"online"`
    Playing   int            `json:"playing"`
    Playlists map[string]int `json:"playlists"`
}

// builds and sends output for player count in status
func create_send_status(s *discordgo.Session) (error) {
    // neither of these return so the bot can apply its "Currently sleeping.." status
    var players, x64_players int
    stats, err := fetch_master_stats()
    if err != nil {
        log.Print("iw4x-discord-bot: failed to fetch player count: ", err)
    } else {
        players = stats.Players
    }

    x64, err := fetch_x64_population()
    if err != nil {
        log.Print("iw4x-discord-bot: failed to fetch x64 player count: ", err)
    } else {
        x64_players = x64.Online
    }

    if players != 0 || x64_players != 0 {
        err := s.UpdateStatusComplex(discordgo.UpdateStatusData { // https://pkg.go.dev/github.com/bwmarrin/discordgo#UpdateStatusData
            Status: "online", // try to prevent the bot from getting sleepy
            Activities: []*discordgo.Activity { // https://pkg.go.dev/github.com/bwmarrin/discordgo#Activity
                {
                    Type: 4, // https://pkg.go.dev/github.com/bwmarrin/discordgo#ActivityType
                    Name: "Custom Status", // i have no idea why this won't work without this but sure
                    State: strconv.Itoa(players) + " playing, " + strconv.Itoa(x64_players) +" on MM",
                },
            },
        })

        if err != nil {
            return err
        }
    } else {
        err := s.UpdateStatusComplex(discordgo.UpdateStatusData {
            Status: "idle",
            Activities: []*discordgo.Activity {
                {
                    Type: 4,
                    Name: "Custom Status",
                    State: "Currently sleeping..",
                },
            },
        })

        if err != nil {
            return err
        }
    }

    return nil
}

func fetch_sale() (string, error) {
    type steam_sale map[string]struct {
        Success bool `json:"success"`
        Data struct {
            PriceOverview struct {
                DiscountPercent int `json:"discount_percent"`
            } `json:"price_overview"`
        } `json:"data"`
    }

    r, err := http.Get("https://store.steampowered.com/api/appdetails?appids=10180&filters=price_overview")
    if err != nil {
        return "0", err
    }
    defer r.Body.Close()

    body, err := io.ReadAll(r.Body)
    if err != nil {
        return "0", err
    }

    if r.StatusCode != http.StatusOK {
        return "0", fmt.Errorf("%s", r.Status)
    }

    var result steam_sale
    if err := json.Unmarshal(body, &result); err != nil {
        return "0", err
    }

    game, ok := result["10180"]
    if !ok || !game.Success {
        return "0", fmt.Errorf("steam returned no price information")
    }

    sale_percentage := game.Data.PriceOverview.DiscountPercent
    sale_output := strconv.Itoa(sale_percentage)

    return sale_output, nil
}

// this function can pull various information about iw4x from the master
func fetch_master_stats() (MasterStats, error) {
    var response MasterStats
    r, err := http.Get("https://master." + base_url + "v1/stats?protocol=153")
    if err != nil {
        return MasterStats{}, err
    }
    defer r.Body.Close()

    body, err := io.ReadAll(r.Body)
    if err != nil {
        return MasterStats{}, err
    }

    if r.StatusCode != http.StatusOK {
        return MasterStats{}, fmt.Errorf("%s", r.Status)
    }

    if err := json.Unmarshal(body, &response); err != nil {
        return MasterStats{}, err
    }

    return response, nil
}

// pulls the player counts of the x64 platform
func fetch_x64_population() (X64Population, error) {
    var response X64Population
    client := http.Client{Timeout: 10 * time.Second}
    r, err := client.Get(x64_population_url)
    if err != nil {
        return X64Population{}, err
    }
    defer r.Body.Close()

    body, err := io.ReadAll(r.Body)
    if err != nil {
        return X64Population{}, err
    }

    if r.StatusCode != http.StatusOK {
        return X64Population{}, fmt.Errorf("%s", r.Status)
    }

    if err := json.Unmarshal(body, &response); err != nil {
        return X64Population{}, err
    }

    return response, nil
}

// this is explicitly for staff only commands, and checks whether or not
// the command issuer has the 'staff' role or not- if not, it will return 1.
// member is nil for webhook messages and anything outside of a guild
func check_permissions(member *discordgo.Member) (bool) {
    // https://pkg.go.dev/github.com/bwmarrin/discordgo#Member
    if member == nil {
        return false
    }
    return slices.Contains(member.Roles, staff_role_id)
}
