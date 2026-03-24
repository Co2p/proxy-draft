package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/briandowns/spinner"
)

const NUM_PLAYERS = 2
const BOOSTERS_PER_PLAYER = 6
const SET_CODES = "lea,leb" // Comma-separated list of set codes (e.g., "lea,blb,lci")
const INCLUDE_TOKEN = true

// Card sizing for printing: 750×1050 pixels at 300 DPI = 63.5×88.9mm (standard MTG card)
const CARD_WIDTH = "750"
const CARD_HEIGHT = "1050"
const CARD_DENSITY = "300"
const CARDS_PER_PAGE = 9
const CARDS_PER_ROW = 3

var (
	cachedCards   []ScryfallCard
	cacheMutex    sync.Mutex
	cacheLoaded   = false
	filteredBySet = make(map[string][]ScryfallCard)
	filterMutex   sync.Mutex
	httpClient    = &http.Client{Timeout: 30 * time.Second}
	setCodesList  []string
)

// Card represents a Magic: The Gathering card
type Card struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ImageURI   string `json:"image_uris"`
	ScryfallID string `json:"scryfall_id"`
}

// ScryfallCard represents the full Scryfall card response
type ScryfallCard struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	ImageURIs  map[string]string `json:"image_uris"`
	ScryfallID string            `json:"scryfall_id"`
	Rarity     string            `json:"rarity"`
	TypeLine   string            `json:"type_line"`
	OracleText string            `json:"oracle_text"`
	AllParts   []interface{}     `json:"all_parts"`
	Set        string            `json:"set"`
	Games      []string          `json:"games"`
	Layout     string            `json:"layout"`
}

// progressReader wraps an io.Reader to show download progress
type progressReader struct {
	reader io.Reader
	total  int64
	read   int64
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.reader.Read(p)
	pr.read += int64(n)
	if pr.total > 0 {
		percent := float64(pr.read) / float64(pr.total) * 100
		fmt.Printf("\rDownloading bulk data: %.1f%% (%d/%d MB)", percent, pr.read/1024/1024, pr.total/1024/1024)
	} else {
		fmt.Printf("\rDownloading bulk data: %d MB read", pr.read/1024/1024)
	}
	return n, err
}

func downloadArt(card ScryfallCard, artFileName string, wg *sync.WaitGroup) (err error) {
	defer wg.Done()

	// Use the normal image if available, otherwise use the small image
	imageURL := card.ImageURIs["normal"]
	if imageURL == "" {
		imageURL = card.ImageURIs["small"]
	}

	if imageURL == "" {
		return fmt.Errorf("no image URL available for card %s", card.Name)
	}

	res, err := httpClient.Get(imageURL)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	file, err := os.Create(artFileName)
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = io.Copy(file, res.Body)
	if err != nil {
		return err
	}

	return nil
}

func getBulkCards() ([]ScryfallCard, error) {
	// Check if already cached in memory
	cacheMutex.Lock()
	if cacheLoaded {
		cards := cachedCards
		cacheMutex.Unlock()
		return cards, nil
	}
	cacheMutex.Unlock()

	cacheFile := "cache/bulk_default_cards.json"
	var cards []ScryfallCard

	// Check if cache file exists
	if _, err := os.Stat(cacheFile); err == nil {
		// Load from cache file
		file, err := os.Open(cacheFile)
		if err == nil {
			defer file.Close()
			if err := json.NewDecoder(file).Decode(&cards); err == nil {
				cacheMutex.Lock()
				cachedCards = cards
				cacheLoaded = true
				cacheMutex.Unlock()
				return cards, nil
			}
		}
	}

	// Fetch bulk data info from Scryfall
	return downloadBulkCards()
}

func downloadBulkCards() ([]ScryfallCard, error) {
	var cards []ScryfallCard

	// Fetch bulk data info
	res, err := httpClient.Get("https://api.scryfall.com/bulk-data")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	var bulkData struct {
		Data []struct {
			Type        string `json:"type"`
			DownloadURI string `json:"download_uri"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&bulkData); err != nil {
		return nil, err
	}

	var downloadURI string
	for _, data := range bulkData.Data {
		if data.Type == "default_cards" {
			downloadURI = data.DownloadURI
			break
		}
	}
	if downloadURI == "" {
		return nil, fmt.Errorf("default_cards bulk data not found")
	}

	// Download the bulk data
	res, err = httpClient.Get(downloadURI)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	pr := &progressReader{reader: res.Body, total: res.ContentLength}

	if err := json.NewDecoder(pr).Decode(&cards); err != nil {
		return nil, err
	}

	fmt.Println() // Newline after progress

	// Save to cache
	os.MkdirAll("cache", 0755)
	cacheFile := "cache/bulk_default_cards.json"
	if file, err := os.Create(cacheFile); err == nil {
		defer file.Close()
		json.NewEncoder(file).Encode(cards)
	}

	cacheMutex.Lock()
	cachedCards = cards
	cacheLoaded = true
	cacheMutex.Unlock()

	return cards, nil
}

// filterCardsBySet returns all cards from a set that are paper-playable and not planar
func filterCardsBySet(allCards []ScryfallCard, setCode string) []ScryfallCard {
	// Check cache first
	filterMutex.Lock()
	if cached, ok := filteredBySet[setCode]; ok {
		filterMutex.Unlock()
		return cached
	}
	filterMutex.Unlock()

	// Filter and cache result
	filteredCards := make([]ScryfallCard, 0, len(allCards)/10)
	for _, card := range allCards {
		if card.Set != setCode || !slices.Contains(card.Games, "paper") ||
			card.Layout == "planar" || card.Layout == "scheme" {
			continue
		}
		filteredCards = append(filteredCards, card)
	}

	filterMutex.Lock()
	filteredBySet[setCode] = filteredCards
	filterMutex.Unlock()

	return filteredCards
}

func getAllCardsFromSet(setCode string) ([]ScryfallCard, error) {
	allCards, err := getBulkCards()
	if err != nil {
		return nil, err
	}

	filteredCards := filterCardsBySet(allCards, setCode)
	fmt.Printf("Found %d cards in set %s\n", len(filteredCards), setCode)

	return filteredCards, nil
}

func getRandomTokenFromSet(setCode string) (*ScryfallCard, error) {
	allCards, err := getBulkCards()
	if err != nil {
		return nil, err
	}

	tokenSet := "t" + setCode
	// Filter tokens from the set with preallocated slice
	tokens := make([]ScryfallCard, 0, len(allCards)/50)
	for _, card := range allCards {
		if card.Set == tokenSet && strings.Contains(strings.ToLower(card.TypeLine), "token") {
			tokens = append(tokens, card)
		}
	}

	if len(tokens) == 0 {
		return nil, fmt.Errorf("no tokens found in set %s", setCode)
	}

	return &tokens[rand.Intn(len(tokens))], nil
}

func getTokenByID(id string) (*ScryfallCard, error) {
	allCards, err := getBulkCards()
	if err != nil {
		return nil, err
	}

	for _, card := range allCards {
		if card.ID == id {
			return &card, nil
		}
	}

	return nil, fmt.Errorf("token with id %s not found", id)
}

// Booster pack distribution constants
const (
	numCommons       = 9
	numUncommons     = 3
	numRaresMythics  = 1
	numBasicLands    = 1
	totalBoosterSize = numCommons + numUncommons + numRaresMythics + numBasicLands
)

// getRandomCards selects random cards from source with two strategies:
// - For small counts: random indexing (allows duplicates, faster)
// - For large counts: partial Fisher-Yates shuffle (ensures uniqueness)
func getRandomCards(source []ScryfallCard, count int) []ScryfallCard {
	if len(source) == 0 || count == 0 {
		return nil
	}
	if count > len(source) {
		count = len(source)
	}

	// For small counts relative to source size, use random indexing
	if count < len(source)/10 {
		selected := make([]ScryfallCard, count)
		for i := 0; i < count; i++ {
			selected[i] = source[rand.Intn(len(source))]
		}
		return selected
	}

	// For larger counts, use partial Fisher-Yates shuffle
	result := make([]ScryfallCard, count)
	indices := make([]int, len(source))
	for i := range indices {
		indices[i] = i
	}
	for i := 0; i < count; i++ {
		j := i + rand.Intn(len(source)-i)
		indices[i], indices[j] = indices[j], indices[i]
		result[i] = source[indices[i]]
	}
	return result
}

// generateProperBoosterPack creates a booster pack with proper MTG distribution
func generateProperBoosterPack(setCode string) ([]ScryfallCard, error) {
	// First, get all cards from the set
	allCards, err := getAllCardsFromSet(setCode)
	if err != nil {
		return nil, err
	}

	// Preallocate slices for rarity categories with estimated capacities
	commons := make([]ScryfallCard, 0, len(allCards)/5)
	uncommons := make([]ScryfallCard, 0, len(allCards)/5)
	raresMythics := make([]ScryfallCard, 0, len(allCards)/2)
	basicLands := make([]ScryfallCard, 0, len(allCards)/30)
	boosterCards := make([]ScryfallCard, 0, totalBoosterSize+1)

	// Categorize cards by rarity in single pass
	for _, card := range allCards {
		typeLineLower := strings.ToLower(card.TypeLine)
		if strings.Contains(typeLineLower, "basic land") {
			basicLands = append(basicLands, card)
		} else {
			switch card.Rarity {
			case "common":
				commons = append(commons, card)
			case "uncommon":
				uncommons = append(uncommons, card)
			case "rare", "mythic":
				raresMythics = append(raresMythics, card)
			}
		}
	}

	fmt.Printf("Commons: %d, Uncommons: %d, Rares/Mythics: %d, Basic Lands: %d\n",
		len(commons), len(uncommons), len(raresMythics), len(basicLands))

	// Validate rarity distribution before adding to booster
	if err := validateRarity(commons, numCommons, "commons"); err != nil {
		return nil, err
	}
	if err := validateRarity(uncommons, numUncommons, "uncommons"); err != nil {
		return nil, err
	}
	if err := validateRarity(raresMythics, numRaresMythics, "rares/mythics"); err != nil {
		return nil, err
	}

	// Try Claude-curated selection; fall back to random if unavailable or on error.
	claudeCards, claudeErr := claudeSelectBooster(context.Background(), setCode, commons, uncommons, raresMythics, basicLands)
	if claudeErr != nil {
		fmt.Printf("Warning: Claude curation failed (%v), using random selection\n", claudeErr)
	}
	if claudeCards != nil && claudeErr == nil {
		boosterCards = append(boosterCards, claudeCards...)
	} else {
		boosterCards = append(boosterCards, getRandomCards(commons, numCommons)...)
		boosterCards = append(boosterCards, getRandomCards(uncommons, numUncommons)...)
		boosterCards = append(boosterCards, getRandomCards(raresMythics, numRaresMythics)...)
		if len(basicLands) > 0 {
			boosterCards = append(boosterCards, getRandomCards(basicLands, numBasicLands)...)
		}
	}

	// Add token if INCLUDE_TOKEN and any card creates tokens
	if INCLUDE_TOKEN && hasTokenCreator(boosterCards) {
		tokenIDList := extractTokenIDs(boosterCards)
		if token := selectToken(setCode, tokenIDList); token != nil {
			boosterCards = append(boosterCards, *token)
		}
	}

	return boosterCards, nil
}

// validateRarity checks if enough cards exist for rarity
func validateRarity(cards []ScryfallCard, needed int, rarity string) error {
	if len(cards) < needed {
		return fmt.Errorf("not enough %s available", rarity)
	}
	return nil
}

// extractTokenIDs collects unique token IDs from card all_parts
func extractTokenIDs(cards []ScryfallCard) []string {
	tokenIDSet := make(map[string]bool, len(cards))
	tokenIDList := make([]string, 0, len(cards))

	for _, card := range cards {
		for _, part := range card.AllParts {
			p, ok := part.(map[string]interface{})
			if !ok {
				continue
			}
			typ, typeOk := p["type_line"].(string)
			id, idOk := p["id"].(string)
			if typeOk && idOk && strings.Contains(strings.ToLower(typ), "token") && !tokenIDSet[id] {
				tokenIDSet[id] = true
				tokenIDList = append(tokenIDList, id)
			}
		}
	}
	return tokenIDList
}

// hasTokenCreator checks if any card in the pack creates tokens
func hasTokenCreator(cards []ScryfallCard) bool {
	for _, card := range cards {
		if strings.Contains(strings.ToLower(card.OracleText), "token") {
			return true
		}
	}
	return false
}

// selectToken returns a token from the set or from available token IDs
func selectToken(setCode string, tokenIDList []string) *ScryfallCard {
	var token *ScryfallCard
	var err error

	if len(tokenIDList) > 0 {
		randomID := tokenIDList[rand.Intn(len(tokenIDList))]
		token, err = getTokenByID(randomID)
	} else {
		token, err = getRandomTokenFromSet(setCode)
	}

	if err != nil {
		fmt.Printf("Warning: Could not get token for set %s: %v\n", setCode, err)
	}
	return token
}

func generateBooster(i int, wg *sync.WaitGroup) error {
	defer wg.Done()

	// Select a random set code from the list
	setCode := setCodesList[rand.Intn(len(setCodesList))]

	// Get cards for the booster pack with proper MTG booster distribution
	cards, err := generateProperBoosterPack(setCode)
	if err != nil {
		fmt.Printf("Error getting cards for booster %d: %v\n", i, err)
		return err
	}

	// Download all card images concurrently
	artFileNames := downloadBoosterImages(cards)

	// Generate PDF pages (9 cards per page)
	return generateBoosterPDFs(i, artFileNames, setCode)
}

// downloadBoosterImages downloads all card images for a booster pack
func downloadBoosterImages(cards []ScryfallCard) []string {
	var subWg sync.WaitGroup
	subWg.Add(len(cards))

	artFileNames := make([]string, len(cards))
	var buf bytes.Buffer
	for i, c := range cards {
		buf.Reset()
		buf.WriteString("./cards/")
		buf.WriteString(c.ID)
		buf.WriteString(".png")
		artFileNames[i] = buf.String()
		go downloadArt(c, artFileNames[i], &subWg)
	}

	subWg.Wait()
	return artFileNames
}

// generateBoosterPDFs creates a single PDF from all card images in a booster
func generateBoosterPDFs(boosterNum int, artFileNames []string, setCode string) error {
	setDir := fmt.Sprintf("./boosters/%s", strings.Replace(SET_CODES, ",", "_", -1))
	// Create set-specific directory if it doesn't exist
	boosterDir := setDir
	if err := os.MkdirAll(boosterDir, 0755); err != nil {
		return fmt.Errorf("failed to create booster directory: %v", err)
	}

	// Try up to 3 times in case of transient file access issues
	maxRetries := 3
	var lastErr error

	for attempt := 0; attempt < maxRetries; attempt++ {
		// Build montage command for all cards (will automatically paginate)
		args := make([]string, 0, len(artFileNames)+7)
		args = append(args, artFileNames...)
		args = append(args,
			"-geometry", CARD_WIDTH+"x"+CARD_HEIGHT,
			"-density", CARD_DENSITY,
			"-tile", fmt.Sprintf("%dx%d", CARDS_PER_ROW, CARDS_PER_PAGE/CARDS_PER_ROW))

		var outputBuf bytes.Buffer
		outputBuf.WriteString(boosterDir)
		outputBuf.WriteString(fmt.Sprintf("/booster-%s-", setCode))
		outputBuf.WriteString(fmt.Sprintf("%d", boosterNum+1))
		outputBuf.WriteString(".pdf")
		args = append(args, outputBuf.String())

		cmd := exec.Command("montage", args...)

		// Capture stderr for debugging
		var stderr bytes.Buffer
		cmd.Stderr = &stderr

		err := cmd.Run()
		if err == nil {
			return nil // Success
		}

		lastErr = err

		// Brief pause before retry to allow file operations to complete
		if attempt < maxRetries-1 {
			time.Sleep(100 * time.Millisecond)
		}
	}

	if lastErr != nil {
		fmt.Fprintf(os.Stderr, "Error generating booster %d PDF after %d attempts: %v\n", boosterNum+1, maxRetries, lastErr)
	}
	return lastErr
}

func main() {
	// Parse comma-separated set codes
	setCodesList = strings.Split(strings.TrimSpace(SET_CODES), ",")
	for i := range setCodesList {
		setCodesList[i] = strings.TrimSpace(setCodesList[i])
	}

	numBoosters := NUM_PLAYERS * BOOSTERS_PER_PLAYER
	fmt.Printf("Generating %d booster packs from sets: %s. ", numBoosters, SET_CODES)
	spin := spinner.New(spinner.CharSets[14], 50*time.Millisecond)
	spin.Start()

	// Concurrently generate boosters.
	var wg sync.WaitGroup
	wg.Add(numBoosters)
	for i := 0; i < numBoosters; i++ {
		go generateBooster(i, &wg)
	}

	wg.Wait()
	spin.Stop()
	fmt.Println(" Done!")
}
